// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers/gorillamux"

	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

// assertMatchesContract validates a recorded response against the embedded OpenAPI contract.
func assertMatchesContract(t *testing.T, req *http.Request, rec *httptest.ResponseRecorder) {
	t.Helper()
	spec, err := gen.GetSpec()
	if err != nil {
		t.Fatal(err)
	}
	spec.Servers = nil // match any host
	router, err := gorillamux.NewRouter(spec)
	if err != nil {
		t.Fatal(err)
	}
	route, params, err := router.FindRoute(req)
	if err != nil {
		t.Fatalf("route not in contract: %v", err)
	}
	out := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route},
		Status:                 rec.Code,
		Header:                 rec.Header(),
		Options:                &openapi3filter.Options{IncludeResponseStatus: true},
	}
	out.SetBodyBytes(rec.Body.Bytes())
	if err := openapi3filter.ValidateResponse(context.Background(), out); err != nil {
		t.Errorf("%s %s -> %d does not match the contract: %v", req.Method, req.URL.Path, rec.Code, err)
	}
}

func TestResponsesMatchContract(t *testing.T) {
	cases := []struct {
		name, path string
		ready      error
	}{
		{"healthz", "/healthz", nil},
		{"readyz ready", "/readyz", nil},
		{"readyz not ready", "/readyz", errors.New("down")},
		{"server-info", "/v1/server-info", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest("GET", tc.path, nil)
			rec := httptest.NewRecorder()
			newTestHandler(tc.ready).ServeHTTP(rec, req)
			assertMatchesContract(t, req, rec)
		})
	}
}

func TestAuthResponsesMatchContract(t *testing.T) {
	e := newTestEnv(t)
	e.checked("GET", "/v1/setup", "", nil)
	setup := map[string]any{"email": "admin@example.com", "name": "Admin", "password": adminPassword, "device_name": "t", "platform": "cli"}
	s := decode[gen.AuthSession](t, e.checked("POST", "/v1/setup", "", setup), 201)
	e.checked("POST", "/v1/setup", "", setup) // 409
	login := map[string]any{"email": "admin@example.com", "password": adminPassword, "device_name": "t", "platform": "ios"}
	l := decode[gen.AuthSession](t, e.checked("POST", "/v1/auth/login", "", login), 200)
	e.checked("POST", "/v1/auth/refresh", "", map[string]any{"refresh_token": l.RefreshToken})
	e.checked("GET", "/v1/me", s.AccessToken, nil)
	e.checked("GET", "/v1/me", "", nil) // 401
	e.checked("PATCH", "/v1/me", s.AccessToken, map[string]any{"name": "Root"})
	e.checked("GET", "/v1/me/sessions", s.AccessToken, nil)
	e.checked("DELETE", "/v1/me/sessions/"+l.Session.Id.String(), s.AccessToken, nil)
	u := decode[gen.User](t, e.checked("POST", "/v1/admin/users", s.AccessToken, map[string]any{"email": "b@example.com", "name": "B", "password": "12345678", "role": "user"}), 201)
	e.checked("GET", "/v1/admin/users", s.AccessToken, nil)
	e.checked("PATCH", "/v1/admin/users/"+u.Id.String(), s.AccessToken, map[string]any{"disabled": true})
	e.checked("POST", "/v1/auth/logout", s.AccessToken, nil)
}

func TestNodeResponsesMatchContract(t *testing.T) {
	e := newTestEnv(t)
	tok := e.setup().AccessToken
	root := e.root(tok)
	e.checked("GET", "/v1/spaces", tok, nil)
	n := decode[gen.Node](t, e.checked("POST", "/v1/folders", tok, map[string]any{"parent_id": root, "name": "Docs"}), 201)
	id := n.Id.String()
	e.checked("POST", "/v1/folders", tok, map[string]any{"parent_id": root, "name": "docs"}) // 409
	e.checked("GET", "/v1/nodes/"+id, tok, nil)
	e.checked("GET", "/v1/nodes/"+root.String()+"/children", tok, nil)
	e.checked("PATCH", "/v1/nodes/"+id, tok, map[string]any{"name": "Documents"})
	e.checked("POST", "/v1/nodes/"+id+"/copy", tok, map[string]any{"parent_id": root})
	e.checked("DELETE", "/v1/nodes/"+id, tok, nil)
	e.checked("GET", "/v1/trash", tok, nil)
	e.checked("POST", "/v1/nodes/"+id+"/restore", tok, nil)
	e.checked("DELETE", "/v1/nodes/"+id, tok, nil)
	e.checked("DELETE", "/v1/trash/"+id, tok, nil)
	e.checked("GET", "/v1/nodes/"+id, tok, nil) // 404
}

func TestFileResponsesMatchContract(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	tok := a.AccessToken
	id := e.putFile(a.User.Id, e.root(tok), "a.pdf", "%PDF-1.7").String()
	e.checked("GET", "/v1/files", tok, nil)
	e.checked("GET", "/v1/files/"+id, tok, nil)
	vs := decode[gen.FileVersionPage](t, e.checked("GET", "/v1/files/"+id+"/versions", tok, nil), 200)
	e.checked("POST", "/v1/files/"+id+"/versions/"+vs.Items[0].Id.String()+"/restore", tok, nil)
	e.checked("PUT", "/v1/files/"+id+"/tags", tok, map[string]any{"tags": []map[string]any{{"name": "x", "source": "ai"}}})
	e.checked("PUT", "/v1/files/"+id+"/favorite", tok, nil)
	e.checked("DELETE", "/v1/files/"+id+"/favorite", tok, nil)
	e.checked("GET", "/v1/tags", tok, nil)
	e.checked("POST", "/v1/tags", tok, map[string]any{"name": "y"})
	e.checked("POST", "/v1/tags", tok, map[string]any{"name": "Y"})
	e.checked("GET", "/v1/files/"+id+"/versions", "", nil) // 401
}

// assertMatchesFileContract validates a response of a raw route against api/openapi.yaml on disk:
// the embedded contract keeps a raw path without its operation (contract §3.2).
func assertMatchesFileContract(t *testing.T, req *http.Request, rec *httptest.ResponseRecorder) {
	t.Helper()
	spec, err := openapi3.NewLoader().LoadFromFile("../../../api/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	spec.Servers = nil // match any host
	router, err := gorillamux.NewRouter(spec)
	if err != nil {
		t.Fatal(err)
	}
	route, params, err := router.FindRoute(req)
	if err != nil {
		t.Fatalf("route not in contract: %v", err)
	}
	in := &openapi3filter.ResponseValidationInput{
		RequestValidationInput: &openapi3filter.RequestValidationInput{Request: req, PathParams: params, Route: route},
		Status:                 rec.Code,
		Header:                 rec.Header(),
		Options:                &openapi3filter.Options{IncludeResponseStatus: true},
	}
	in.SetBodyBytes(rec.Body.Bytes())
	if err := openapi3filter.ValidateResponse(context.Background(), in); err != nil {
		t.Errorf("%s %s -> %d does not match the contract: %v", req.Method, req.URL.Path, rec.Code, err)
	}
}

func TestContentMatchesContract(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	id := e.putFile(a.User.Id, e.root(a.AccessToken), "a.pdf", pdfBody)
	path := "/v1/files/" + id.String() + "/content"
	cases := []struct {
		target, token, rangeHeader string
		status                     int
	}{
		{path, a.AccessToken, "", http.StatusOK},
		{path, a.AccessToken, "bytes=0-4", http.StatusPartialContent},
		{path, a.AccessToken, "bytes=100-", http.StatusRequestedRangeNotSatisfiable},
		{path, "", "", http.StatusUnauthorized},
		{"/v1/files/018f3b5e-7c1a-7000-8000-0000000000f6/content", a.AccessToken, "", http.StatusNotFound},
	}
	for _, tc := range cases {
		req := request("GET", tc.target, tc.token, nil)
		if tc.rangeHeader != "" {
			req.Header.Set("Range", tc.rangeHeader)
		}
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Errorf("GET %s (Range %q) = %d, want %d", tc.target, tc.rangeHeader, rec.Code, tc.status)
		}
		assertMatchesFileContract(t, req, rec)
	}
}
