// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/buildinfo"
	"github.com/syvoray/sfm/server/internal/httpapi"
)

type fakeReady struct{ err error }

func (f fakeReady) Ready(context.Context) error { return f.err }

func newTestHandler(ready error) http.Handler {
	return httpapi.NewHandler(httpapi.Deps{
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		Ready:      fakeReady{err: ready},
		InstanceID: uuid.MustParse("018f3b5e-7c1a-7000-8000-000000000001"),
	})
}

func TestHealthz(t *testing.T) {
	rec := do(newTestHandler(nil), "GET", "/healthz", nil)
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("status = %d, content-type = %q", rec.Code, rec.Header().Get("Content-Type"))
	}
	assertJSONEqual(t, rec.Body.String(), `{"status":"ok"}`)
}

func TestReadyzReady(t *testing.T) {
	rec := do(newTestHandler(nil), "GET", "/readyz", nil)
	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	assertJSONEqual(t, rec.Body.String(), `{"status":"ready"}`)
}

func TestReadyzNotReadyHidesDriverError(t *testing.T) {
	h := newTestHandler(errors.New("dial tcp 10.0.0.5:5432: connect: connection refused"))
	rec := do(h, "GET", "/readyz", nil)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	p := decodeProblem(t, rec)
	if p["code"] != "not_ready" || p["detail"] != "database unavailable" {
		t.Errorf("problem = %v", p)
	}
	if strings.Contains(rec.Body.String(), "10.0.0.5") {
		t.Errorf("response leaks the driver error: %s", rec.Body.String())
	}
}

func TestServerInfo(t *testing.T) {
	defer func(v, c string) { buildinfo.Version, buildinfo.Commit = v, c }(buildinfo.Version, buildinfo.Commit)
	buildinfo.Version, buildinfo.Commit = "1.2.3", "abc1234"

	rec := do(newTestHandler(nil), "GET", "/v1/server-info", nil)
	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	assertJSONEqual(t, rec.Body.String(), `{
		"name": "Syvoray File Master", "version": "1.2.3", "commit": "abc1234",
		"api_version": "v1", "instance_id": "018f3b5e-7c1a-7000-8000-000000000001",
		"min_client_version": "0.1.0", "features": [], "limits": {}
	}`)
}

func TestUnknownRouteIsProblem404(t *testing.T) {
	rec := do(newTestHandler(nil), "GET", "/nope", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404", rec.Code)
	}
	p := decodeProblem(t, rec)
	if p["code"] != "not_found" {
		t.Errorf("code = %v", p["code"])
	}
	if id := rec.Header().Get("X-Request-Id"); id == "" || p["request_id"] != id {
		t.Errorf("request_id = %v, header = %q", p["request_id"], id)
	}
}

func TestWrongMethodIsProblem405(t *testing.T) {
	rec := do(newTestHandler(nil), "POST", "/healthz", nil)
	if rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", rec.Code)
	}
	if allow := rec.Header().Get("Allow"); !strings.Contains(allow, "GET") {
		t.Errorf("Allow = %q, want it to contain GET", allow)
	}
	if p := decodeProblem(t, rec); p["code"] != "method_not_allowed" {
		t.Errorf("code = %v", p["code"])
	}
}
