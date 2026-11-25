// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package analysis_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/syvoray/sfm/server/internal/analysis"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/testutil/ingesttest"
)

func TestTaxonomyDefaultsAndReplace(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	st := analysis.NewStore(env.Store)
	cats, err := st.Taxonomy(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, c := range cats {
		keys = append(keys, c.Key)
	}
	want := []string{"finance", "legal", "identity", "work", "education", "health", "home", "travel", "personal", "media", "tech", "reference", "other"}
	if !slices.Equal(keys, want) || cats[10].Label != "Technology" || cats[0].Description == "" {
		t.Fatalf("default taxonomy = %+v", cats)
	}

	stored, err := st.ReplaceTaxonomy(ctx, []analysis.Category{{Key: "finance", Label: "Money"}, {Key: "other", Label: "Other"}})
	if err != nil || len(stored) != 2 {
		t.Fatalf("replace: %+v, %v", stored, err)
	}
	if got, _ := st.Taxonomy(ctx); len(got) != 2 || got[0].Label != "Money" {
		t.Errorf("after replace: %+v", got)
	}
	node, v := env.AddFile(t, "a.pdf", []byte("%PDF"))
	_, err = st.Correct(ctx, env.SpaceID, node.ID, v.ID, analysis.Correction{Category: strp("legal")})
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Code != "unknown_category" {
		t.Errorf("a removed key must be refused: %v", err)
	}
}

func TestValidateTaxonomy(t *testing.T) {
	ok := analysis.Category{Key: "other", Label: "Other"}
	many := make([]analysis.Category, 41)
	for i := range many {
		many[i] = analysis.Category{Key: fmt.Sprintf("k%d", i), Label: "L"}
	}
	cases := map[string][]analysis.Category{
		"empty":            nil,
		"duplicate key":    {ok, ok},
		"uppercase key":    {{Key: "Finance", Label: "Finance"}},
		"key with a digit": {{Key: "1x", Label: "X"}},
		"empty label":      {{Key: "x", Label: " "}},
		"long label":       {{Key: "x", Label: strings.Repeat("a", 61)}},
		"long description": {{Key: "x", Label: "X", Description: strings.Repeat("a", 201)}},
		"41 categories":    many,
	}
	for name, cats := range cases {
		var ae *apperr.Error
		if err := analysis.ValidateTaxonomy(cats); !errors.As(err, &ae) || ae.Kind != apperr.Invalid || ae.Code != "invalid_taxonomy" {
			t.Errorf("%s: err = %v, want invalid_taxonomy", name, err)
		}
	}
	if err := analysis.ValidateTaxonomy(analysis.DefaultTaxonomy()); err != nil {
		t.Errorf("the default taxonomy must be valid: %v", err)
	}
}

func TestReplaceTaxonomyTrimsLabels(t *testing.T) {
	env := ingesttest.New(t)
	st := analysis.NewStore(env.Store)
	stored, err := st.ReplaceTaxonomy(context.Background(), []analysis.Category{{Key: "finance", Label: "  Money ", Description: " Bills. "}})
	if err != nil {
		t.Fatal(err)
	}
	got, _ := st.Taxonomy(context.Background())
	if want := []analysis.Category{{Key: "finance", Label: "Money", Description: "Bills."}}; !slices.Equal(stored, want) || !slices.Equal(got, want) {
		t.Errorf("stored %+v, read back %+v, want %+v", stored, got, want)
	}
}
