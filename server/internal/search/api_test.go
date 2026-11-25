// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
	"github.com/syvoray/sfm/server/internal/search"
)

func TestFiltersFromAPI(t *testing.T) {
	folder := uuid.New()
	from, to := time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	kinds := []gen.SearchFiltersMediaKinds{gen.SearchFiltersMediaKinds("image"), gen.SearchFiltersMediaKinds("video")}
	got, err := search.FiltersFromAPI(gen.SearchFilters{
		FolderId: &folder, MediaKinds: &kinds, Categories: &[]string{"legal"}, Tags: &[]string{" aluguel "},
		Mime: &[]string{"application/pdf"}, Language: ptr("pt-BR"), HasNotes: ptr(true),
		Date: &gen.SearchDateRange{Field: gen.SearchDateRangeField("captured_at"), From: &from, To: &to},
	})
	want := search.Filters{FolderID: &folder, MediaKinds: []string{"image", "video"}, Categories: []string{"legal"},
		Tags: []string{"aluguel"}, MIME: []string{"application/pdf"}, Language: "pt-BR", HasNotes: ptr(true),
		Date: &search.DateRange{Field: "captured_at", From: &from, To: &to}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("FiltersFromAPI = %+v, %v", got, err)
	}
	if back, err := search.FiltersFromAPI(search.FiltersToAPI(want)); err != nil || !reflect.DeepEqual(back, want) {
		t.Errorf("round trip = %+v, %v", back, err)
	}
	if got, err := search.FiltersFromAPI(gen.SearchFilters{}); err != nil || !reflect.DeepEqual(got, search.Filters{}) {
		t.Errorf("empty filters = %+v, %v", got, err)
	}
	if api := search.FiltersToAPI(search.Filters{}); !reflect.DeepEqual(api, gen.SearchFilters{}) {
		t.Errorf("FiltersToAPI of nothing = %+v", api)
	}
	bad := []gen.SearchFilters{
		{MediaKinds: &[]gen.SearchFiltersMediaKinds{"hologram"}},
		{Tags: &[]string{"  "}},
		{Date: &gen.SearchDateRange{Field: "deleted_at", From: &from}},
		{Date: &gen.SearchDateRange{Field: "created_at", From: &to, To: &from}},
	}
	for i, f := range bad {
		var ae *apperr.Error
		if _, err := search.FiltersFromAPI(f); !errors.As(err, &ae) || ae.Kind != apperr.Invalid || ae.Code != "filters_invalid" {
			t.Errorf("case %d: %v", i, err)
		}
	}
}

// Nothing checks a request against the contract before FiltersFromAPI (P07 uses it too): it enforces
// the bounds of SearchFilters itself. Lengths count characters, not bytes.
func TestFiltersFromAPIEnforcesTheContractBounds(t *testing.T) {
	text := func(n int) string { return strings.Repeat("é", n) }
	list := func(n, size int) *[]string {
		out := make([]string, n)
		for i := range out {
			out[i] = text(size)
		}
		return &out
	}
	kinds := func(n int) *[]gen.SearchFiltersMediaKinds {
		out := make([]gen.SearchFiltersMediaKinds, n)
		for i := range out {
			out[i] = "document"
		}
		return &out
	}
	within := gen.SearchFilters{MediaKinds: kinds(8), Categories: list(20, 64), Tags: list(20, 100), Mime: list(20, 255), Language: ptr(text(35))}
	if _, err := search.FiltersFromAPI(within); err != nil {
		t.Errorf("filters at the bounds: %v", err)
	}
	if _, err := search.FiltersFromAPI(gen.SearchFilters{Language: ptr("pt")}); err != nil {
		t.Errorf("a language of 2 characters: %v", err)
	}
	beyond := map[string]gen.SearchFilters{
		"9 media kinds":                 {MediaKinds: kinds(9)},
		"21 categories":                 {Categories: list(21, 1)},
		"a category of 65 characters":   {Categories: list(1, 65)},
		"21 tags":                       {Tags: list(21, 1)},
		"a tag of 101 characters":       {Tags: list(1, 101)},
		"21 MIME types":                 {Mime: list(21, 1)},
		"a MIME type of 256 characters": {Mime: list(1, 256)},
		"a language of 1 character":     {Language: ptr("p")},
		"a language of 36 characters":   {Language: ptr(text(36))},
	}
	for name, f := range beyond {
		var ae *apperr.Error
		if _, err := search.FiltersFromAPI(f); !errors.As(err, &ae) || ae.Kind != apperr.Invalid || ae.Code != "filters_invalid" {
			t.Errorf("%s: %v; want filters_invalid", name, err)
		}
	}
}
