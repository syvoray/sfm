// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package ai is the server's only door to models: the rest of the code asks for a role (chat,
// vision, asr, embed, rerank) and never knows which provider, runtime or model answers.
package ai

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

type Role string

const (
	RoleChat   Role = "chat"
	RoleVision Role = "vision"
	RoleASR    Role = "asr"
	RoleEmbed  Role = "embed"
	RoleRerank Role = "rerank"
)

// Use selects the per-use settings of a role (spec §9.8).
type Use string

const (
	UseAnalyze       Use = "analyze"        // chat
	UseQuery         Use = "query"          // chat, query understanding
	UseAsk           Use = "ask"            // chat
	UseDescribeImage Use = "describe_image" // vision
	UseDescribeVideo Use = "describe_video" // vision
)

var (
	ErrNoModel       = errors.New("ai: the role has no model")             // not configured
	ErrUnavailable   = errors.New("ai: the role's model is unavailable")   // configured, unhealthy
	ErrBudget        = errors.New("ai: the daily budget is exhausted")     // background work only
	ErrInvalidOutput = errors.New("ai: the model output did not validate") // after the repair attempts
	// ErrPromptTooLong: after capping, fewer than MinOutputTokens remain for the answer; no request is sent.
	ErrPromptTooLong = errors.New("ai: the prompt leaves no room for the answer in the model's context window")
)

// MinOutputTokens is the smallest answer budget Chat and ChatStream accept after capping.
const MinOutputTokens = 64

// ParkReason maps the three availability errors to the jobs.Park reason for role ("model:vision",
// "nomodel:asr", "budget:chat"). ok is false for any other error.
func ParkReason(role Role, err error) (reason string, ok bool) {
	switch {
	case err == nil:
		return "", false
	case errors.Is(err, ErrUnavailable):
		return "model:" + string(role), true
	case errors.Is(err, ErrNoModel):
		return "nomodel:" + string(role), true
	case errors.Is(err, ErrBudget):
		return "budget:" + string(role), true
	}
	return "", false
}

type Part struct { // exactly one field set
	Text      string
	ImageJPEG []byte
	AudioWAV  []byte
}

type Message struct {
	Role  string // "user" | "assistant"
	Parts []Part
}

type ChatRequest struct {
	Use        Use
	System     string
	Messages   []Message
	Schema     json.RawMessage // optional JSON Schema; the reply is validated against it and returned in ChatResponse.JSON
	Background bool            // pipeline work: counts against the ingestion budget
}

type Usage struct {
	InputTokens  int
	OutputTokens int
	AudioSeconds float64
	Documents    int
}

type ChatResponse struct {
	Text  string
	JSON  json.RawMessage
	Model string
	Usage Usage
}

type Limits struct {
	ContextTokens       int
	MaxOutputTokens     int
	MaxImages           int // per request
	MaxImageEdge        int // pixels, longest side
	EmbedMaxInputTokens int
	RerankMaxDocs       int
	ASRMaxClipSeconds   int
}

type EmbedKind string

const (
	EmbedQuery    EmbedKind = "query"
	EmbedDocument EmbedKind = "document"
)

// EmbedModel identifies an embedding model for the index fingerprint (spec §12.4).
type EmbedModel struct {
	ID            uuid.UUID // ai_models row
	Family        string    // catalog family, or the provider's model name when unknown to the catalog
	Dimension     int       // after any configured reduction
	FormatVersion string    // changes when the query/document formatting changes
}

type RerankResult struct {
	Scores []float64 // Scores[i] belongs to docs[i]
	Cutoff float64   // the calibrated relevance cut-off of the bound reranker
}

type RoleStatus struct {
	Role      Role   `json:"role"`
	Bound     bool   `json:"bound"`
	Available bool   `json:"available"`
	Locality  string `json:"locality,omitempty"` // "local" | "external" | ""
	Provider  string `json:"provider"`           // display label of the connection
	Model     string `json:"model"`
	Reason    string `json:"reason,omitempty"` // why it is unavailable, when it is
}

// Roles lists the five roles in the order the API shows them.
var Roles = []Role{RoleChat, RoleVision, RoleASR, RoleEmbed, RoleRerank}

// ParseRole accepts exactly one of the five role names.
func ParseRole(s string) (Role, error) {
	for _, r := range Roles {
		if s == string(r) {
			return r, nil
		}
	}
	return "", fmt.Errorf("ai: unknown role %q (chat, vision, asr, embed or rerank)", s)
}

// Role returns the role a use belongs to: analyze, query and ask are chat; describe_image and
// describe_video are vision.
func (u Use) Role() Role {
	switch u {
	case UseAnalyze, UseQuery, UseAsk:
		return RoleChat
	case UseDescribeImage, UseDescribeVideo:
		return RoleVision
	}
	return ""
}

// UsesOf lists the uses of a role in a fixed order; empty for asr, embed and rerank.
func UsesOf(role Role) []Use {
	switch role {
	case RoleChat:
		return []Use{UseAnalyze, UseQuery, UseAsk}
	case RoleVision:
		return []Use{UseDescribeImage, UseDescribeVideo}
	}
	return nil
}

// EventStatus is the SSE event published when the state of a role changes (contract §4.7).
const EventStatus = "ai.status"

// Why a role is unavailable (RoleStatus.Reason), in the order Status checks them (Task 15).
const (
	ReasonNotConfigured      = "not_configured"
	ReasonConnectionDisabled = "connection_disabled"
	ReasonExternalDenied     = "external_denied"
	ReasonNeedsConfirmation  = "needs_confirmation"
	ReasonConnectionDown     = "connection_down"
	ReasonModelMissing       = "model_missing"
	ReasonModelFailing       = "model_failing"
	ReasonProbePending       = "probe_pending"
	ReasonProbeFailed        = "probe_failed"
)
