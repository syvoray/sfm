// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

// Bounds of the contract's SearchFilters: items per list (maxItems) and characters per value
// (maxLength).
const (
	maxFilterMediaKinds = 8
	maxFilterValues     = 20 // categories, tags and MIME types, each
	maxCategoryLength   = 64
	maxTagLength        = 100
	maxMIMELength       = 255
	minLanguageLength   = 2
	maxLanguageLength   = 35
)

func filtersInvalid(detail string) error {
	return apperr.New(apperr.Invalid, "filters_invalid", detail)
}

// FiltersFromAPI converts the contract's SearchFilters into Filters, trimming strings and
// validating values: the contract's bounds (items per list, characters per value), known media
// kinds, non-empty categories, tags and MIME types, a known date field and from before to.
// apperr.Invalid "filters_invalid" otherwise. P07 uses it for questions.
func FiltersFromAPI(f gen.SearchFilters) (Filters, error) {
	var out Filters
	if f.FolderId != nil {
		id := *f.FolderId
		out.FolderID = &id
	}
	if f.MediaKinds != nil {
		if len(*f.MediaKinds) > maxFilterMediaKinds {
			return Filters{}, filtersInvalid(fmt.Sprintf("at most %d media kinds", maxFilterMediaKinds))
		}
		for _, k := range *f.MediaKinds {
			kind := strings.TrimSpace(string(k))
			if !slices.Contains(MediaKinds, kind) {
				return Filters{}, filtersInvalid("unknown media kind " + kind)
			}
			out.MediaKinds = append(out.MediaKinds, kind)
		}
	}
	var err error
	if out.Categories, err = texts(f.Categories, "category", "categories", maxCategoryLength); err != nil {
		return Filters{}, err
	}
	if out.Tags, err = texts(f.Tags, "tag", "tags", maxTagLength); err != nil {
		return Filters{}, err
	}
	if out.MIME, err = texts(f.Mime, "MIME type", "MIME types", maxMIMELength); err != nil {
		return Filters{}, err
	}
	if f.Language != nil {
		if n := utf8.RuneCountInString(*f.Language); n < minLanguageLength || n > maxLanguageLength {
			return Filters{}, filtersInvalid(fmt.Sprintf("the language has %d to %d characters", minLanguageLength, maxLanguageLength))
		}
		out.Language = strings.TrimSpace(*f.Language)
	}
	if f.HasNotes != nil {
		b := *f.HasNotes
		out.HasNotes = &b
	}
	if d := f.Date; d != nil {
		field := strings.TrimSpace(string(d.Field))
		if !slices.Contains(dateFields, field) {
			return Filters{}, filtersInvalid("the date field is created_at, updated_at or captured_at")
		}
		if d.From != nil && d.To != nil && !d.From.Before(*d.To) {
			return Filters{}, filtersInvalid("the date range ends before it starts")
		}
		out.Date = &DateRange{Field: field, From: d.From, To: d.To}
	}
	return out, nil
}

// texts trims a list of at most maxFilterValues strings of at most maxLength characters each,
// refusing a blank one; a list that is present and empty is nil.
func texts(in *[]string, one, many string, maxLength int) ([]string, error) {
	if in == nil {
		return nil, nil
	}
	if len(*in) > maxFilterValues {
		return nil, filtersInvalid(fmt.Sprintf("at most %d %s", maxFilterValues, many))
	}
	var out []string
	for _, s := range *in {
		if utf8.RuneCountInString(s) > maxLength {
			return nil, filtersInvalid(fmt.Sprintf("a %s has at most %d characters", one, maxLength))
		}
		s = strings.TrimSpace(s)
		if s == "" {
			return nil, filtersInvalid("a " + one + " cannot be blank")
		}
		out = append(out, s)
	}
	return out, nil
}

// FiltersToAPI is the reverse; empty fields are left out.
func FiltersToAPI(f Filters) gen.SearchFilters {
	var out gen.SearchFilters
	if f.FolderID != nil {
		id := *f.FolderID
		out.FolderId = &id
	}
	if len(f.MediaKinds) > 0 {
		kinds := make([]gen.SearchFiltersMediaKinds, len(f.MediaKinds))
		for i, k := range f.MediaKinds {
			kinds[i] = gen.SearchFiltersMediaKinds(k)
		}
		out.MediaKinds = &kinds
	}
	list := func(s []string) *[]string {
		if len(s) == 0 {
			return nil
		}
		c := slices.Clone(s)
		return &c
	}
	out.Categories, out.Tags, out.Mime = list(f.Categories), list(f.Tags), list(f.MIME)
	if f.Language != "" {
		l := f.Language
		out.Language = &l
	}
	if f.HasNotes != nil {
		b := *f.HasNotes
		out.HasNotes = &b
	}
	if f.Date != nil {
		out.Date = &gen.SearchDateRange{Field: gen.SearchDateRangeField(f.Date.Field), From: f.Date.From, To: f.Date.To}
	}
	return out
}
