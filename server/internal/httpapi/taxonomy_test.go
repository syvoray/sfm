// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi_test

import (
	"net/http"
	"testing"

	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

func TestTaxonomyRoutes(t *testing.T) {
	a := newP05API(t)
	got := decode[gen.Taxonomy](t, a.checked("GET", "/v1/taxonomy", a.token, nil), http.StatusOK)
	if len(got.Categories) != 13 || got.Categories[0].Key != "finance" || got.Categories[12].Key != "other" {
		t.Fatalf("default taxonomy = %+v", got)
	}
	body := map[string]any{"categories": []map[string]any{{"key": "finance", "label": "Dinheiro"}, {"key": "other", "label": "Outros"}}}
	problemCode(t, a.checked("PUT", "/v1/admin/taxonomy", a.stranger(), body), http.StatusForbidden)
	stored := decode[gen.Taxonomy](t, a.checked("PUT", "/v1/admin/taxonomy", a.token, body), http.StatusOK)
	if len(stored.Categories) != 2 || stored.Categories[0].Label != "Dinheiro" {
		t.Errorf("stored = %+v", stored)
	}
	if got := decode[gen.Taxonomy](t, a.checked("GET", "/v1/taxonomy", a.token, nil), http.StatusOK); len(got.Categories) != 2 {
		t.Errorf("after replace = %+v", got)
	}
	dup := map[string]any{"categories": []map[string]any{{"key": "a", "label": "A"}, {"key": "a", "label": "B"}}}
	if code := problemCode(t, a.checked("PUT", "/v1/admin/taxonomy", a.token, dup), http.StatusUnprocessableEntity); code != "invalid_taxonomy" {
		t.Errorf("code = %q", code)
	}
}
