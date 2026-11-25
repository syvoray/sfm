// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestParseUnderstanding(t *testing.T) {
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	cats := []string{"legal", "finance"}
	tags := []string{"Aluguel", "Férias 2023"}
	raw := json.RawMessage(`{"media_kinds":["image","hologram"],"categories":["legal","astrology"],
		"tags":["aluguel","ferias 2023","unknown"],"date_field":"captured_at","date_from":"2023-01-01","date_to":"2024-01-01"}`)
	from, to := time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC), time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	want := Filters{MediaKinds: []string{"image"}, Categories: []string{"legal"}, Tags: []string{"Aluguel", "Férias 2023"},
		Date: &DateRange{Field: "captured_at", From: &from, To: &to}}
	if got := parseUnderstanding(raw, cats, tags, now); !reflect.DeepEqual(got, want) {
		t.Errorf("parseUnderstanding = %+v, want %+v", got, want)
	}
	open := parseUnderstanding(json.RawMessage(`{"date_from":"2023-05-01"}`), nil, nil, now)
	if open.Date == nil || open.Date.Field != "created_at" || open.Date.To != nil {
		t.Errorf("open range = %+v", open.Date)
	}
	for _, bad := range []string{
		`{"date_from":"2024-01-01","date_to":"2023-01-01"}`,
		`{"date_from":"1800-01-01"}`,
		`{"date_from":"2031-01-01"}`,
		`{"date_from":"22/11/2026"}`,
		`{"date_field":"deleted_at","date_from":"2023-01-01"}`,
		`{"media_kinds":["hologram"]}`,
		`not json`,
	} {
		if f := parseUnderstanding(json.RawMessage(bad), cats, tags, now); !reflect.DeepEqual(f, Filters{}) {
			t.Errorf("%s: got %+v, want nothing", bad, f)
		}
	}
}

// The inferred filters go back to the client as inferred_filters, and from there into a request's
// filters: they stay within the contract's SearchFilters, at most 20 categories and 20 tags, the
// first ones of the reply.
func TestParseUnderstandingKeepsTheContractBounds(t *testing.T) {
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	var cats, tags []string
	for i := range 25 {
		cats, tags = append(cats, fmt.Sprintf("cat%02d", i)), append(tags, fmt.Sprintf("tag%02d", i))
	}
	raw, err := json.Marshal(map[string]any{"categories": cats, "tags": tags})
	if err != nil {
		t.Fatal(err)
	}
	got := parseUnderstanding(raw, cats, tags, now)
	if !slices.Equal(got.Categories, cats[:20]) || !slices.Equal(got.Tags, tags[:20]) {
		t.Errorf("%d categories and %d tags inferred; want the first 20 of each", len(got.Categories), len(got.Tags))
	}
}

func TestMergeKeepsExplicitFilters(t *testing.T) {
	folder := uuid.New()
	explicit := Filters{FolderID: &folder, MediaKinds: []string{"document"}}
	inferred := Filters{MediaKinds: []string{"image"}, Tags: []string{"aluguel"}}
	applied, used := merge(explicit, inferred)
	if !reflect.DeepEqual(applied, Filters{FolderID: &folder, MediaKinds: []string{"document"}, Tags: []string{"aluguel"}}) {
		t.Errorf("applied = %+v", applied)
	}
	if !reflect.DeepEqual(used, Filters{Tags: []string{"aluguel"}}) {
		t.Errorf("used = %+v", used)
	}
}

func TestUnderstandSchema(t *testing.T) {
	type schema struct {
		Properties map[string]struct {
			Items struct {
				Enum []string `json:"enum"`
			} `json:"items"`
		} `json:"properties"`
		AdditionalProperties bool `json:"additionalProperties"`
	}
	var full, bare schema
	if err := json.Unmarshal(understandSchema([]string{"legal"}, []string{"aluguel"}), &full); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(full.Properties["media_kinds"].Items.Enum, MediaKinds) || full.AdditionalProperties ||
		!slices.Equal(full.Properties["categories"].Items.Enum, []string{"legal"}) ||
		!slices.Equal(full.Properties["tags"].Items.Enum, []string{"aluguel"}) {
		t.Errorf("schema = %+v", full)
	}
	if err := json.Unmarshal(understandSchema(nil, nil), &bare); err != nil {
		t.Fatal(err)
	}
	if _, ok := bare.Properties["categories"]; ok {
		t.Error("no categories known: the property must be left out")
	}
	if _, ok := bare.Properties["tags"]; ok {
		t.Error("no tags known: the property must be left out")
	}
}
