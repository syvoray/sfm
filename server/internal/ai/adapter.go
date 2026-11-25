// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/ai/netguard"
)

// Endpoint is everything a protocol adapter needs to reach one connection.
type Endpoint struct {
	BaseURL  string           // without a trailing slash
	Header   http.Header      // authentication, the preset's fixed headers and the extra headers, opened
	Client   *http.Client     // always from netguard.Policy.NewClient
	Settings catalog.Settings // the preset's settings with the connection's options merged
}

// ChatCall is one chat request as an adapter sends it.
type ChatCall struct {
	Model       string
	System      string
	Messages    []Message
	MaxTokens   int             // 0 = the adapter's default
	Temperature *float64        // nil = not sent
	Extra       map[string]any  // the reasoning fragment; deep-merged into the body after Settings.Chat.ExtraBody
	Output      string          // "" (text), catalog.TierJSONSchema or catalog.TierJSONObject
	Schema      json.RawMessage // with TierJSONSchema; the adapter strips Settings.Chat.SchemaStrip from it
}

// Why a chat reply ended.
const (
	FinishStop    = "stop"
	FinishLength  = "length"
	FinishRefusal = "refusal"
	FinishFilter  = "content_filter"
)

// ChatResult is a chat reply as the adapter read it.
type ChatResult struct {
	Text         string // as the model wrote it; may contain inline reasoning
	Reasoning    string // reasoning returned in a separate field; never shown to anyone
	FinishReason string // one of the Finish constants, or the provider's own value
	Refusal      string
	Model        string // the model the provider says answered
	Usage        Usage
	Cost         *float64 // US dollars, when the provider reports it
}

// EmbedCall is one embedding request.
type EmbedCall struct {
	Model  string
	Inputs []string       // already formatted by the model's profile
	Params map[string]any // the profile's query_params or document_params
}

// EmbedResult is the vectors of an EmbedCall.
type EmbedResult struct {
	Vectors [][]float32 // in input order, as the provider returned them
	Usage   Usage
	Cost    *float64
}

// RerankCall is one rerank request.
type RerankCall struct {
	Model     string
	Query     string
	Documents []string
}

// RerankScores is the relevance of each document of a RerankCall.
type RerankScores struct {
	Scores []float64 // Scores[i] belongs to Documents[i]
	Usage  Usage
	Cost   *float64
}

// ASRCall is one transcription request.
type ASRCall struct {
	Model    string
	WAV      []byte
	Language string // ISO-639-1 hint; "" = let the model detect it
	Prompt   string
}

// ASRResult is the transcript of an ASRCall.
type ASRResult struct {
	Text     string
	Language string // "" when the provider does not say
	Usage    Usage
	Cost     *float64
}

// DiscoveredModel is what a provider's listing says about one model.
type DiscoveredModel struct {
	Name    string
	Roles   []Role          // suggested by the listing; empty when it does not say
	Profile catalog.Profile // the discovery layer of the model's profile
}

// ChatProtocol speaks chat (and vision) to one connection.
type ChatProtocol interface {
	Chat(ctx context.Context, call ChatCall) (ChatResult, error)
	// ChatStream calls onDelta with raw text deltas as they arrive, synchronously on the goroutine
	// that called ChatStream and never after it returns, and returns the whole result.
	ChatStream(ctx context.Context, call ChatCall, onDelta func(string)) (ChatResult, error)
}

// EmbedProtocol speaks embeddings to one connection.
type EmbedProtocol interface {
	Embed(ctx context.Context, call EmbedCall) (EmbedResult, error)
}

// RerankProtocol speaks rerank to one connection.
type RerankProtocol interface {
	Rerank(ctx context.Context, call RerankCall) (RerankScores, error)
}

// ASRProtocol speaks transcription to one connection.
type ASRProtocol interface {
	Transcribe(ctx context.Context, call ASRCall) (ASRResult, error)
}

// Discoverer lists the models of one connection.
type Discoverer interface {
	Names(ctx context.Context) ([]string, error)           // one cheap request; every health tick
	Models(ctx context.Context) ([]DiscoveredModel, error) // may make one request per model
}

// ChatRef is how rerank-llm and asr-chat reach the chat protocol of their own model.
type ChatRef struct {
	Chat  ChatProtocol
	Tier  string         // the model's structured output tier
	Extra map[string]any // the model's reasoning fragment for "off"
}

// Protocols builds adapters by name. adapters.New() is the production implementation; it reaches the
// Service through Deps, so that package ai never imports its own subpackage (Task 11).
type Protocols interface {
	Chat(adapter string, ep Endpoint) (ChatProtocol, error)
	Embed(adapter string, ep Endpoint) (EmbedProtocol, error)
	Rerank(adapter string, ep Endpoint, chat ChatRef) (RerankProtocol, error)
	ASR(adapter string, ep Endpoint, chat ChatRef) (ASRProtocol, error)
	Discoverer(method string, ep Endpoint) (Discoverer, error)
}

// ProviderError is any non-2xx answer from a provider.
type ProviderError struct {
	Status     int
	Type       string        // the provider's error code or type, when it gives one
	Message    string        // at most 500 bytes
	RetryAfter time.Duration // from Retry-After, in seconds or as an HTTP date; 0 when absent
}

// maxProviderMessage is the longest ProviderError.Message kept, in bytes.
const maxProviderMessage = 500

// Error: "provider answered <status> (<type>): <message>", without "(<type>)" when Type is empty.
func (e *ProviderError) Error() string {
	s := "provider answered " + strconv.Itoa(e.Status)
	if e.Type != "" {
		s += " (" + e.Type + ")"
	}
	if e.Message != "" {
		s += ": " + e.Message
	}
	return s
}

// Retryable: 408, 425, 429, 500, 502, 503, 504 and 529.
func (e *ProviderError) Retryable() bool {
	switch e.Status {
	case 408, 425, 429, 500, 502, 503, 504, 529:
		return true
	}
	return false
}

// NewProviderError reads the message and type from the shapes providers use:
// {"error":{"message","code"|"type"}} (a string code wins over type), {"type":"error","error":{"type","message"}},
// {"object":"error","message","type"}, {"error":"text"} and plain text.
func NewProviderError(status int, header http.Header, body []byte) *ProviderError {
	typ, msg := errorShape(body)
	return &ProviderError{
		Status:     status,
		Type:       cutUTF8(typ, 100),
		Message:    cutUTF8(strings.TrimSpace(msg), maxProviderMessage),
		RetryAfter: retryAfter(header),
	}
}

// errorShape finds the type and the message in an error body.
func errorShape(body []byte) (typ, msg string) {
	var doc map[string]json.RawMessage
	if json.Unmarshal(body, &doc) != nil {
		return "", string(body) // plain text, or JSON that is not an object
	}
	if raw, ok := doc["error"]; ok {
		var text string
		if json.Unmarshal(raw, &text) == nil { // {"error":"text"}, with TEI's "error_type" when present
			_ = json.Unmarshal(doc["error_type"], &typ)
			return typ, text
		}
		var inner struct {
			Message string          `json:"message"`
			Type    string          `json:"type"`
			Code    json.RawMessage `json:"code"`
		}
		if json.Unmarshal(raw, &inner) == nil && (inner.Message != "" || inner.Type != "") {
			typ = inner.Type
			var code string
			if json.Unmarshal(inner.Code, &code) == nil && code != "" {
				typ = code
			}
			return typ, inner.Message
		}
	}
	var flat struct {
		Message string `json:"message"`
		Type    string `json:"type"`
		Detail  string `json:"detail"` // FastAPI's own errors
	}
	_ = json.Unmarshal(body, &flat)
	switch {
	case flat.Message != "":
		return flat.Type, flat.Message
	case flat.Detail != "":
		return "", flat.Detail
	}
	return "", string(body)
}

// retryAfter reads Retry-After as seconds or as an HTTP date; 0 when absent or in the past.
func retryAfter(h http.Header) time.Duration {
	v := strings.TrimSpace(h.Get("Retry-After"))
	if v == "" {
		return 0
	}
	if n, err := strconv.Atoi(v); err == nil {
		if n < 0 {
			return 0
		}
		return time.Duration(n) * time.Second
	}
	if t, err := http.ParseTime(v); err == nil {
		if d := time.Until(t); d > 0 {
			return d
		}
	}
	return 0
}

// IsTransport reports whether err happened before the provider answered: refused, reset, closed
// early, TLS failure. Never true for a netguard refusal, a context error or a ProviderError.
func IsTransport(err error) bool {
	if err == nil || errors.Is(err, netguard.ErrExternalAddress) || errors.Is(err, netguard.ErrCrossHostRedirect) ||
		errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	var pe *ProviderError
	if errors.As(err, &pe) {
		return false
	}
	var op *net.OpError
	var cert *tls.CertificateVerificationError
	return errors.As(err, &op) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) ||
		errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNREFUSED) || errors.As(err, &cert)
}

// transportFailure is IsTransport, plus what only the context tells apart: a dial or TLS handshake
// that timed out, or a name that did not resolve, while ctx still had time. (A dial timeout satisfies
// errors.Is(err, context.DeadlineExceeded), which IsTransport reads as the call's own deadline.)
func transportFailure(ctx context.Context, err error) bool {
	if IsTransport(err) {
		return true
	}
	if err == nil || ctx.Err() != nil {
		return false
	}
	var pe *ProviderError
	if errors.As(err, &pe) {
		return false
	}
	var dns *net.DNSError
	var ne net.Error
	return errors.As(err, &dns) || errors.As(err, &ne) && ne.Timeout()
}

// addUsage sums two usages.
func addUsage(a, b Usage) Usage {
	return Usage{
		InputTokens:  a.InputTokens + b.InputTokens,
		OutputTokens: a.OutputTokens + b.OutputTokens,
		AudioSeconds: a.AudioSeconds + b.AudioSeconds,
		Documents:    a.Documents + b.Documents,
	}
}
