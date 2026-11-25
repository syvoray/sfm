// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi_test

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/httpapi"
)

func writeErr(t *testing.T, log *slog.Logger, err error) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest("GET", "/x", nil)
	req = req.WithContext(httpapi.WithLogger(req.Context(), log))
	rec := httptest.NewRecorder()
	httpapi.WriteError(rec, req, err)
	return rec
}

func TestWriteErrorMapsEveryKind(t *testing.T) {
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	cases := map[apperr.Kind]int{
		apperr.Unauthenticated: 401, apperr.Forbidden: 403, apperr.NotFound: 404, apperr.Conflict: 409,
		apperr.Invalid: 422, apperr.RateLimited: 429, apperr.Unavailable: 503,
	}
	for kind, status := range cases {
		rec := writeErr(t, quiet, apperr.New(kind, "", "shown to the client"))
		if rec.Code != status || httpapi.StatusOf(kind) != status {
			t.Errorf("%s: status = %d, StatusOf = %d, want %d", kind, rec.Code, httpapi.StatusOf(kind), status)
		}
		p := decodeProblem(t, rec)
		if p["code"] != string(kind) || p["detail"] != "shown to the client" {
			t.Errorf("%s: problem = %v", kind, p)
		}
	}
	if got := httpapi.StatusOf("made_up"); got != 500 {
		t.Errorf("unknown kind = %d, want 500", got)
	}
}

func TestWriteErrorUsesCodeAndHidesCause(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	err := fmt.Errorf("layer: %w", apperr.Wrap(apperr.Conflict, "name_conflict", "taken", errors.New("secret-cause")))
	rec := writeErr(t, log, err)
	if p := decodeProblem(t, rec); rec.Code != 409 || p["code"] != "name_conflict" || p["detail"] != "taken" {
		t.Errorf("status = %d, problem = %v", rec.Code, p)
	}
	if strings.Contains(rec.Body.String(), "secret-cause") {
		t.Errorf("response leaks the cause: %s", rec.Body.String())
	}
	if !strings.Contains(logs.String(), "secret-cause") {
		t.Errorf("cause was not logged: %s", logs.String())
	}
}

func TestWriteErrorUnknownErrorIs500WithoutDetail(t *testing.T) {
	var logs bytes.Buffer
	rec := writeErr(t, slog.New(slog.NewJSONHandler(&logs, nil)), errors.New("dial tcp 10.0.0.5:5432: refused"))
	p := decodeProblem(t, rec)
	if rec.Code != 500 || p["code"] != "internal" {
		t.Errorf("status = %d, problem = %v", rec.Code, p)
	}
	if _, ok := p["detail"]; ok || strings.Contains(rec.Body.String(), "10.0.0.5") {
		t.Errorf("response leaks the error: %s", rec.Body.String())
	}
	if !strings.Contains(logs.String(), "10.0.0.5") || !strings.Contains(logs.String(), `"level":"ERROR"`) {
		t.Errorf("error was not logged at Error level: %s", logs.String())
	}
}

func TestWriteErrorWithoutALoggerInTheContext(t *testing.T) {
	rec := httptest.NewRecorder()
	httpapi.WriteError(rec, httptest.NewRequest("GET", "/x", nil), apperr.New(apperr.NotFound, "node_not_found", ""))
	if p := decodeProblem(t, rec); rec.Code != 404 || p["code"] != "node_not_found" {
		t.Errorf("status = %d, problem = %v", rec.Code, p)
	}
}

func TestUnauthenticatedAsksForBearer(t *testing.T) {
	rec := writeErr(t, slog.New(slog.NewTextHandler(io.Discard, nil)), apperr.New(apperr.Unauthenticated, "", ""))
	if got := rec.Header().Get("WWW-Authenticate"); got != "Bearer" {
		t.Errorf("WWW-Authenticate = %q, want Bearer", got)
	}
}
