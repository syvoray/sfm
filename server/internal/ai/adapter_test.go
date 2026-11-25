// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai_test

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"syscall"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/netguard"
)

func TestNewProviderErrorReadsEveryShape(t *testing.T) {
	cases := []struct{ name, body, wantType, wantMsg string }{
		{"openai", `{"error":{"message":"Rate limit reached","type":"requests","code":"rate_limit_exceeded"}}`, "rate_limit_exceeded", "Rate limit reached"},
		{"anthropic", `{"type":"error","error":{"type":"overloaded_error","message":"Overloaded"},"request_id":"req_1"}`, "overloaded_error", "Overloaded"},
		{"vllm", "{\"object\":\"error\",\"message\":\"The model `x` does not exist.\",\"type\":\"NotFoundError\",\"code\":404}", "NotFoundError", "The model `x` does not exist."},
		{"llama.cpp", `{"error":{"code":503,"message":"Loading model","type":"unavailable_error"}}`, "unavailable_error", "Loading model"},
		{"ollama", `{"error":"model \"x\" not found, try pulling it first"}`, "", `model "x" not found, try pulling it first`},
		{"plain text", "upstream connect error", "", "upstream connect error"},
	}
	for _, tc := range cases {
		e := ai.NewProviderError(500, http.Header{}, []byte(tc.body))
		if e.Type != tc.wantType || e.Message != tc.wantMsg || e.Status != 500 {
			t.Errorf("%s: got %+v", tc.name, e)
		}
	}
	long := ai.NewProviderError(400, nil, []byte(strings.Repeat("é", 1000)))
	if len(long.Message) > 500 || !utf8.ValidString(long.Message) {
		t.Errorf("message of %d bytes, valid UTF-8 %v", len(long.Message), utf8.ValidString(long.Message))
	}
	if e := ai.NewProviderError(429, http.Header{"Retry-After": {"7"}}, nil); e.RetryAfter != 7*time.Second {
		t.Errorf("Retry-After seconds = %v", e.RetryAfter)
	}
	date := time.Now().Add(10 * time.Second).UTC().Format(http.TimeFormat)
	if e := ai.NewProviderError(429, http.Header{"Retry-After": {date}}, nil); e.RetryAfter < 8*time.Second || e.RetryAfter > 11*time.Second {
		t.Errorf("Retry-After date = %v", e.RetryAfter)
	}
	if got := ai.NewProviderError(429, nil, []byte(`{"type":"error","error":{"type":"rate_limit_error","message":"slow down"}}`)).Error(); got != "provider answered 429 (rate_limit_error): slow down" {
		t.Errorf("Error() = %q", got)
	}
}

func TestRetryable(t *testing.T) {
	for status, want := range map[int]bool{408: true, 425: true, 429: true, 500: true, 502: true, 503: true, 504: true, 529: true,
		400: false, 401: false, 403: false, 404: false, 413: false, 422: false} {
		if got := (&ai.ProviderError{Status: status}).Retryable(); got != want {
			t.Errorf("%d: Retryable = %v", status, got)
		}
	}
}

func TestIsTransport(t *testing.T) {
	refused := &url.Error{Op: "Post", URL: "http://x", Err: &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}}
	guarded := &url.Error{Op: "Post", URL: "http://x", Err: &net.OpError{Op: "dial", Net: "tcp",
		Err: fmt.Errorf("%w: x resolves to 203.0.113.1", netguard.ErrExternalAddress)}}
	cases := map[string]struct {
		err  error
		want bool
	}{
		"refused":   {refused, true},
		"early EOF": {&url.Error{Op: "Post", URL: "http://x", Err: io.ErrUnexpectedEOF}, true},
		"reset":     {fmt.Errorf("read: %w", syscall.ECONNRESET), true},
		"netguard":  {guarded, false},
		"redirect":  {&url.Error{Op: "Post", URL: "http://x", Err: netguard.ErrCrossHostRedirect}, false},
		"provider":  {&ai.ProviderError{Status: 503}, false},
		"cancelled": {context.Canceled, false},
		"deadline":  {&url.Error{Op: "Post", URL: "http://x", Err: context.DeadlineExceeded}, false},
	}
	for name, tc := range cases {
		if got := ai.IsTransport(tc.err); got != tc.want {
			t.Errorf("%s: IsTransport = %v", name, got)
		}
	}
}

func TestNewProviderErrorReadsFastAPIAndTEIErrors(t *testing.T) {
	if e := ai.NewProviderError(404, nil, []byte(`{"detail":"Not Found"}`)); e.Message != "Not Found" || e.Type != "" {
		t.Errorf("FastAPI: %+v", e)
	}
	if e := ai.NewProviderError(413, nil, []byte(`{"error":"Input validation error: too long","error_type":"Validation"}`)); e.Message != "Input validation error: too long" || e.Type != "Validation" {
		t.Errorf("TEI: %+v", e)
	}
	if got := (&ai.ProviderError{Status: 503}).Error(); got != "provider answered 503" {
		t.Errorf("Error() without a message = %q", got)
	}
}

func TestIsTransportCountsTLSAndEarlyClose(t *testing.T) {
	tlsErr := &url.Error{Op: "Post", URL: "https://x", Err: &tls.CertificateVerificationError{Err: errors.New("unknown authority")}}
	if !ai.IsTransport(tlsErr) || !ai.IsTransport(io.EOF) || ai.IsTransport(nil) {
		t.Error("a certificate failure and an early EOF are transport errors; nil is not")
	}
}
