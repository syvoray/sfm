// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/httpapi"
)

func echoID() http.Handler {
	return httpapi.RequestID(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, httpapi.RequestIDFrom(r.Context()))
	}))
}

func TestRequestIDKeepsValidInbound(t *testing.T) {
	rec := do(echoID(), "GET", "/", map[string]string{"X-Request-Id": "abc-123_X.y"})
	if got := rec.Header().Get("X-Request-Id"); got != "abc-123_X.y" {
		t.Errorf("response header = %q", got)
	}
	if rec.Body.String() != "abc-123_X.y" {
		t.Errorf("context id = %q", rec.Body.String())
	}
}

func TestRequestIDReplacesInvalidInbound(t *testing.T) {
	for _, in := range []string{"", strings.Repeat("a", 65), "has space", "pct%0Aenc", "semi;colon"} {
		rec := do(echoID(), "GET", "/", map[string]string{"X-Request-Id": in})
		got := rec.Header().Get("X-Request-Id")
		id, err := uuid.Parse(got)
		if err != nil || id.Version() != 7 {
			t.Errorf("inbound %q: response id %q is not a UUIDv7", in, got)
		}
		if rec.Body.String() != got {
			t.Errorf("inbound %q: context id %q differs from header %q", in, rec.Body.String(), got)
		}
	}
}

func TestRecoverAnswers500AndKeepsServing(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	mux := http.NewServeMux()
	mux.HandleFunc("GET /boom", func(http.ResponseWriter, *http.Request) { panic("boom-secret") })
	mux.HandleFunc("GET /ok", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	h := httpapi.RequestID(httpapi.Recover(log)(mux))

	rec := do(h, "GET", "/boom", nil)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
	if p := decodeProblem(t, rec); p["code"] != "internal" {
		t.Errorf("code = %v, want internal", p["code"])
	}
	if body := rec.Body.String(); strings.Contains(body, "boom-secret") || strings.Contains(body, "goroutine") {
		t.Errorf("response leaks panic details: %s", body)
	}
	if !strings.Contains(logs.String(), "boom-secret") {
		t.Errorf("panic value was not logged: %s", logs.String())
	}
	if rec := do(h, "GET", "/ok", nil); rec.Code != http.StatusNoContent {
		t.Errorf("server stopped serving after a panic: %d", rec.Code)
	}
}

func TestRecoverRepanicsAbortHandler(t *testing.T) {
	h := httpapi.Recover(slog.New(slog.NewTextHandler(io.Discard, nil)))(
		http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(http.ErrAbortHandler) }))
	defer func() {
		r := recover()
		if err, _ := r.(error); !errors.Is(err, http.ErrAbortHandler) {
			t.Errorf("recovered %v, want http.ErrAbortHandler", r)
		}
	}()
	do(h, "GET", "/", nil)
}

func TestAccessLogRecord(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	h := httpapi.RequestID(httpapi.AccessLog(log)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTeapot)
		_, _ = io.WriteString(w, "nope")
	})))
	do(h, "GET", "/teapot", nil)

	var rec map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &rec); err != nil {
		t.Fatalf("want exactly one JSON record, got %q: %v", logs.String(), err)
	}
	if rec["method"] != "GET" || rec["path"] != "/teapot" || rec["status"] != float64(418) || rec["bytes"] != float64(4) {
		t.Errorf("record = %v", rec)
	}
	if id, _ := rec["request_id"].(string); id == "" {
		t.Errorf("request_id missing: %v", rec)
	}
	if _, ok := rec["duration_ms"]; !ok {
		t.Errorf("duration_ms missing: %v", rec)
	}
}

func TestAccessLogDemotesProbes(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelInfo}))
	h := httpapi.AccessLog(log)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	do(h, "GET", "/healthz", nil)
	do(h, "GET", "/readyz", nil)
	if logs.Len() != 0 {
		t.Errorf("probe requests must not be logged at Info: %s", logs.String())
	}
}

func TestAccessLogWriterSupportsFlush(t *testing.T) {
	h := httpapi.AccessLog(slog.New(slog.NewTextHandler(io.Discard, nil)))(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if err := http.NewResponseController(w).Flush(); err != nil {
				t.Errorf("Flush through the wrapper: %v", err)
			}
		}))
	do(h, "GET", "/stream", nil)
}

func TestAccessLogTruncatesLongMethod(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	h := httpapi.AccessLog(log)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	do(h, strings.Repeat("M", 4096), "/x", nil)

	var rec map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(logs.Bytes()), &rec); err != nil {
		t.Fatalf("want one JSON record, got %q: %v", logs.String(), err)
	}
	if m, _ := rec["method"].(string); len(m) > 32 {
		t.Errorf("logged method is %d bytes long, want at most 32", len(m))
	}
}
