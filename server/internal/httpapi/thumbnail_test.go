// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"

	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"
	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/testutil/filestest"
	"github.com/syvoray/sfm/server/internal/thumbs"
	"github.com/syvoray/sfm/server/internal/toolrun"
)

func assertRawMatchesContract(t *testing.T, req *http.Request, rec *httptest.ResponseRecorder) {
	t.Helper()
	spec := loadContractFile(t)
	spec.Servers = nil
	router, err := gorillamux.NewRouter(spec)
	if err != nil {
		t.Fatal(err)
	}
	route, params, err := router.FindRoute(req)
	if err != nil {
		t.Fatalf("route not in the contract: %v", err)
	}
	in := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route},
		Status:                 rec.Code,
		Header:                 rec.Header(),
		Options:                &openapi3filter.Options{IncludeResponseStatus: true},
	}
	in.SetBodyBytes(rec.Body.Bytes())
	if err := openapi3filter.ValidateResponse(context.Background(), in); err != nil {
		t.Errorf("%s %s -> %d does not match the contract: %v", req.Method, req.URL, rec.Code, err)
	}
}

type thumbEnv struct {
	w    *filestest.World
	th   *thumbs.Store
	mux  *http.ServeMux
	node files.Node
	v    files.Version
}

// placeThumbs writes stand-in thumbnails ("<label>-256", "<label>-1024"): these tests need no ffmpeg.
func placeThumbs(t *testing.T, th *thumbs.Store, sha, label string) {
	t.Helper()
	for _, size := range thumbs.Sizes {
		p := th.Path(sha, size)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(fmt.Sprintf("%s-%d", label, size)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func newThumbEnv(t *testing.T) *thumbEnv {
	t.Helper()
	w := filestest.New(t)
	th := thumbs.NewStore(filepath.Join(w.DataDir, "thumbs"), toolrun.Options{})
	n, v := w.PutFile(t, context.Background(), w.Root.ID, "photo.jpg", []byte("first version"))
	placeThumbs(t, th, v.BlobSHA256, "v1")
	mux := http.NewServeMux()
	mux.Handle("GET /v1/files/{id}/thumbnail", NewThumbnailHandler(w.Files, w.Signer, th))
	return &thumbEnv{w: w, th: th, mux: mux, node: n, v: v}
}

func (e *thumbEnv) get(target string, p *auth.Principal, header map[string]string) (*http.Request, *httptest.ResponseRecorder) {
	req := httptest.NewRequest("GET", target, nil)
	if p != nil {
		req = req.WithContext(auth.WithPrincipal(req.Context(), *p))
	}
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.mux.ServeHTTP(rec, req)
	return req, rec
}

func (e *thumbEnv) owner() *auth.Principal {
	return &auth.Principal{UserID: e.w.UserID, Role: auth.RoleUser}
}

func (e *thumbEnv) url(node uuid.UUID, query string) string {
	return "/v1/files/" + node.String() + "/thumbnail" + query
}

func problemCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	if ct := rec.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("Content-Type = %q, body %s", ct, rec.Body)
	}
	var p struct{ Code string }
	_ = json.Unmarshal(rec.Body.Bytes(), &p)
	return p.Code
}

func TestThumbnailWithBearer(t *testing.T) {
	e := newThumbEnv(t)
	req, rec := e.get(e.url(e.node.ID, ""), e.owner(), nil)
	if rec.Code != 200 || rec.Body.String() != "v1-256" || rec.Header().Get("Content-Type") != "image/jpeg" ||
		rec.Header().Get("ETag") != `"`+e.v.BlobSHA256+`-256"` || rec.Header().Get("Cache-Control") != "private, no-cache" {
		t.Errorf("%d %q %v", rec.Code, rec.Body, rec.Header())
	}
	assertRawMatchesContract(t, req, rec)
	if _, rec := e.get(e.url(e.node.ID, "?size=1024"), e.owner(), nil); rec.Body.String() != "v1-1024" {
		t.Errorf("size=1024 body = %q", rec.Body)
	}
}

func TestThumbnailRejectsOtherSizes(t *testing.T) {
	e := newThumbEnv(t)
	req, rec := e.get(e.url(e.node.ID, "?size=300"), e.owner(), nil)
	if rec.Code != http.StatusUnprocessableEntity || problemCode(t, rec) != "invalid_size" {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	assertRawMatchesContract(t, req, rec)
}

func TestThumbnailSignedURLServesItsVersion(t *testing.T) {
	e := newThumbEnv(t)
	_, v2 := e.w.PutFile(t, context.Background(), e.w.Root.ID, "photo.jpg", []byte("second version"))
	placeThumbs(t, e.th, v2.BlobSHA256, "v2")
	token := e.w.Signer.Token(e.w.UserID, e.node.ID, e.v.ID)
	if _, rec := e.get(e.url(e.node.ID, "?t="+url.QueryEscape(token)), nil, nil); rec.Code != 200 || rec.Body.String() != "v1-256" {
		t.Errorf("signed URL of v1: %d %q", rec.Code, rec.Body)
	}
	if _, rec := e.get(e.url(e.node.ID, ""), e.owner(), nil); rec.Body.String() != "v2-256" {
		t.Errorf("bearer must get the current version: %q", rec.Body)
	}
}

func TestThumbnailRejectsATokenOfAnotherFile(t *testing.T) {
	e := newThumbEnv(t)
	other, ov := e.w.PutFile(t, context.Background(), e.w.Root.ID, "other.jpg", []byte("other"))
	token := e.w.Signer.Token(e.w.UserID, other.ID, ov.ID)
	req, rec := e.get(e.url(e.node.ID, "?t="+url.QueryEscape(token)), nil, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	problemCode(t, rec) // the code itself is P02 part A's choice; the body must still be a problem
	assertRawMatchesContract(t, req, rec)
}

func TestThumbnailWithoutCredentials(t *testing.T) {
	e := newThumbEnv(t)
	if _, rec := e.get(e.url(e.node.ID, ""), nil, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
}

func TestThumbnailOfAnotherUsersFileIsNotFound(t *testing.T) {
	e := newThumbEnv(t)
	stranger, _ := e.w.AddUser(t)
	_, rec := e.get(e.url(e.node.ID, ""), &auth.Principal{UserID: stranger, Role: auth.RoleUser}, nil)
	if rec.Code != http.StatusNotFound || problemCode(t, rec) == "no_thumbnail" {
		t.Errorf("%d %s: a stranger must not learn whether a thumbnail exists", rec.Code, rec.Body)
	}
}

func TestThumbnailNotMadeYet(t *testing.T) {
	e := newThumbEnv(t)
	n, _ := e.w.PutFile(t, context.Background(), e.w.Root.ID, "fresh.jpg", []byte("no thumbnail yet"))
	req, rec := e.get(e.url(n.ID, ""), e.owner(), nil)
	if rec.Code != http.StatusNotFound || problemCode(t, rec) != "no_thumbnail" {
		t.Errorf("%d %s", rec.Code, rec.Body)
	}
	assertRawMatchesContract(t, req, rec)
}

func TestThumbnailConditionalGet(t *testing.T) {
	e := newThumbEnv(t)
	req, rec := e.get(e.url(e.node.ID, ""), e.owner(), map[string]string{"If-None-Match": `"` + e.v.BlobSHA256 + `-256"`})
	if rec.Code != http.StatusNotModified || rec.Body.Len() != 0 {
		t.Errorf("%d %q", rec.Code, rec.Body)
	}
	assertRawMatchesContract(t, req, rec)
}
