// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/httpapi"
	"github.com/syvoray/sfm/server/internal/testutil/ingesttest"
)

// p05API is the whole API over an ingesttest environment, with the P05 dependencies, and the
// owner's access token.
type p05API struct {
	t     *testing.T
	h     *ingesttest.Harness
	srv   http.Handler
	token string
}

func newP05API(t *testing.T) *p05API {
	t.Helper()
	env := ingesttest.New(t)
	h := ingesttest.NewHarness(t, env)
	d := httpapi.Deps{
		Logger:     slog.New(slog.NewTextHandler(io.Discard, nil)),
		Ready:      env.Store,
		InstanceID: uuid.MustParse("018f3b5e-7c1a-7000-8000-000000000001"),
		Auth:       env.Auth, Files: env.Files, Content: env.Signer, Blobs: env.Blobs,
		AI:        env.AI, // P04
		Artifacts: env.Artifacts, Analyses: h.Analyses, Notes: h.Notes, Ingest: h.Ingest,
	}
	// Queue and Thumbs (P02 part B) stay nil: these tests use neither the queue admin route nor thumbnails.
	return &p05API{t: t, h: h, srv: httpapi.NewHandler(d), token: env.Token(t, env.Email)}
}

// checked serves the request as token's user and validates the response against the contract.
func (a *p05API) checked(method, target, token string, body any) *httptest.ResponseRecorder {
	a.t.Helper()
	req := request(method, target, token, body)
	rec := httptest.NewRecorder()
	a.srv.ServeHTTP(rec, req)
	assertMatchesContract(a.t, req, rec)
	return rec
}

// stranger creates another user and returns his token.
func (a *p05API) stranger() string {
	a.h.Env.NewUser(a.t, "stranger@example.com")
	return a.h.Env.Token(a.t, "stranger@example.com")
}

// do serves a prepared request and validates the response against the embedded contract.
func (a *p05API) do(req *http.Request) *httptest.ResponseRecorder {
	a.t.Helper()
	rec := httptest.NewRecorder()
	a.srv.ServeHTTP(rec, req)
	assertMatchesContract(a.t, req, rec)
	return rec
}
