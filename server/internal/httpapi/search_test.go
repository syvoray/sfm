// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/httpapi"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
	"github.com/syvoray/sfm/server/internal/index/indextest"
	"github.com/syvoray/sfm/server/internal/search"
)

// searchFiles stands in for *files.Service: every user reads the corpus space, no file can be authorized
// and Hydrate shows nothing, so the responses carry no File (P02 tests the File schema).
type searchFiles struct{ space uuid.UUID }

func (f searchFiles) AccessibleSpaces(context.Context, uuid.UUID) ([]uuid.UUID, error) {
	return []uuid.UUID{f.space}, nil
}
func (searchFiles) Authorize(context.Context, auth.Principal, uuid.UUID, files.Access) (files.Node, error) {
	return files.Node{}, apperr.New(apperr.NotFound, "not_found", "no such file")
}
func (searchFiles) TopTags(context.Context, uuid.UUID, int) ([]string, error) { return nil, nil }
func (searchFiles) Hydrate(context.Context, auth.Principal, []uuid.UUID) ([]files.FileView, error) {
	return nil, nil
}

func newSearchEnv(t *testing.T) (*testEnv, string) {
	t.Helper()
	c := indextest.NewCorpus(t)
	c.Add(t, indextest.CorpusFile{Name: "contrato.pdf", Texts: []string{"reajuste anual"}})
	svc := search.New(search.Deps{Qdrant: c.Qdrant, Index: c.Catalog, AI: c.AI, Files: searchFiles{space: c.Space},
		Queries: c.Store.Queries(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, search.Options{})
	e := newTestEnv(t, func(d *httpapi.Deps) { d.Search = svc })
	return e, e.setup().AccessToken
}

func TestSearchRoutesMatchTheContract(t *testing.T) {
	e, token := newSearchEnv(t)
	res := decode[gen.SearchResponse](t, e.checked("POST", "/v1/search", token, map[string]any{
		"query": "reajuste", "filters": map[string]any{"media_kinds": []string{"document"}}}), http.StatusOK)
	if res.NextCursor != nil || res.Hits == nil || res.AppliedFilters.MediaKinds == nil || res.Degraded == nil {
		t.Errorf("search = %+v", res)
	}
	if _, ok := res.TimingsMs["total"]; !ok {
		t.Errorf("timings = %v", res.TimingsMs)
	}
	page := decode[gen.FilePage](t, e.checked("GET", "/v1/suggest?q=contrato", token, nil), http.StatusOK)
	if page.Items == nil || page.NextCursor != nil {
		t.Errorf("suggest = %+v", page)
	}
	if rec := e.checked("GET", "/v1/files/"+uuid.NewString()+"/similar", token, nil); rec.Code != http.StatusNotFound {
		t.Errorf("similar to an unknown file: %d %s", rec.Code, rec.Body)
	}
	rec := e.checked("POST", "/v1/search", token, map[string]any{"query": "x", "filters": map[string]any{"media_kinds": []string{"hologram"}}})
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "filters_invalid") {
		t.Errorf("bad filter: %d %s", rec.Code, rec.Body)
	}
	if rec := e.call("POST", "/v1/search", "", map[string]any{"query": "x"}); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token: %d", rec.Code)
	}
}

// Nothing checks requests against the contract before the handlers: the search routes enforce its
// bounds themselves, with 422 and a code, as the other routes do with pageLimit. Lengths count
// characters, not bytes.
func TestSearchRoutesEnforceTheContractBounds(t *testing.T) {
	e, token := newSearchEnv(t)
	text := func(n int) string { return strings.Repeat("é", n) }
	spaces := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = uuid.NewString()
		}
		return out
	}
	tags := func(n, size int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = text(size)
		}
		return out
	}
	similar := "/v1/files/" + uuid.NewString() + "/similar"
	cases := []struct {
		name, method, target string
		body                 any
		code                 string
	}{
		{"suggest limit 0", "GET", "/v1/suggest?q=contrato&limit=0", nil, "invalid_limit"},
		{"suggest limit 21", "GET", "/v1/suggest?q=contrato&limit=21", nil, "invalid_limit"},
		{"suggest limit beyond int32", "GET", "/v1/suggest?q=contrato&limit=2147483648", nil, "invalid_limit"},
		{"suggest text of 201 characters", "GET", "/v1/suggest?q=" + url.QueryEscape(text(201)), nil, "query_too_long"},
		{"similar limit 0", "GET", similar + "?limit=0", nil, "invalid_limit"},
		{"similar limit 51", "GET", similar + "?limit=51", nil, "invalid_limit"},
		{"search query of 1001 characters", "POST", "/v1/search", map[string]any{"query": text(1001)}, "query_too_long"},
		{"search in 51 spaces", "POST", "/v1/search", map[string]any{"query": "reajuste", "space_ids": spaces(51)}, "too_many_spaces"},
		{"search limit 0", "POST", "/v1/search", map[string]any{"query": "reajuste", "limit": 0}, "invalid_limit"},
		{"search limit 51", "POST", "/v1/search", map[string]any{"query": "reajuste", "limit": 51}, "invalid_limit"},
		{"search with 21 tags", "POST", "/v1/search", map[string]any{"query": "reajuste", "filters": map[string]any{"tags": tags(21, 1)}}, "filters_invalid"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if code := problemCode(t, e.checked(tc.method, tc.target, token, tc.body), http.StatusUnprocessableEntity); code != tc.code {
				t.Errorf("code %q, want %q", code, tc.code)
			}
		})
	}
	if rec := e.checked("GET", "/v1/suggest?limit=20&q="+url.QueryEscape(text(200)), token, nil); rec.Code != http.StatusOK {
		t.Errorf("suggest at the bounds: %d %s", rec.Code, rec.Body)
	}
	if rec := e.checked("GET", similar+"?limit=50", token, nil); rec.Code != http.StatusNotFound {
		t.Errorf("similar at the bounds: %d %s; want the 404 of an unknown file", rec.Code, rec.Body)
	}
	body := map[string]any{"query": text(1000), "space_ids": spaces(50), "limit": 50, "filters": map[string]any{"tags": tags(20, 100)}}
	if rec := e.checked("POST", "/v1/search", token, body); rec.Code != http.StatusOK {
		t.Errorf("search at the bounds: %d %s", rec.Code, rec.Body)
	}
}

func TestSearchRoutesWithoutAService(t *testing.T) {
	e := newTestEnv(t)
	if rec := e.checked("POST", "/v1/search", e.setup().AccessToken, map[string]any{"query": "x"}); rec.Code != http.StatusServiceUnavailable {
		t.Errorf("search without a service: %d %s", rec.Code, rec.Body)
	}
}
