// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package analysis_test

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/analysis"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/store/db"
	"github.com/syvoray/sfm/server/internal/testutil/ingesttest"
)

func sample(category string) analysis.Result {
	return analysis.Result{
		Title: "Rental contract", Summary: "Lease of apartment 12.", Category: category, DocType: "contract",
		Language: "pt-BR", Entities: analysis.Entities{People: []string{"Ana Souza"}, Places: []string{"Santos"}},
		KeyDates:    []analysis.KeyDate{{Date: "2024-03-15", Label: "signature"}},
		Amounts:     []analysis.Amount{{Value: 2500, Currency: "BRL", Label: "monthly rent"}},
		Sensitivity: "personal", SuggestedName: "rental-contract-2024.pdf", Confidence: 0.9,
		Tags: []string{"aluguel"}, Model: "fake-chat", PipelineVersion: 1,
	}
}

func save(t *testing.T, env *ingesttest.Env, st *analysis.Store, node files.Node, v files.Version, r analysis.Result) analysis.Details {
	t.Helper()
	var d analysis.Details
	err := env.Store.InTx(context.Background(), func(tx pgx.Tx, _ *db.Queries) error {
		var err error
		d, err = st.SaveModel(context.Background(), tx, env.SpaceID, node.ID, v.ID, r)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func strp(s string) *string { return &s }

func TestGetMissingAnalysis(t *testing.T) {
	env := ingesttest.New(t)
	if _, found, err := analysis.NewStore(env.Store).Get(context.Background(), uuid.New()); found || err != nil {
		t.Errorf("found=%v err=%v, want false and nil", found, err)
	}
}

func TestSaveModelThenGet(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	st := analysis.NewStore(env.Store)
	node, v := env.AddFile(t, "contrato.pdf", []byte("%PDF"))
	head := env.ChangeHead(t)
	save(t, env, st, node, v, sample("legal"))

	a, found, err := st.Get(ctx, node.ID)
	if err != nil || !found {
		t.Fatalf("found=%v err=%v", found, err)
	}
	want := analysis.Analysis{
		NodeID: node.ID, VersionID: v.ID, Title: "Rental contract", Summary: "Lease of apartment 12.",
		Category: "legal", DocType: "contract", Language: "pt-BR",
		Entities:    analysis.Entities{People: []string{"Ana Souza"}, Places: []string{"Santos"}},
		KeyDates:    []analysis.KeyDate{{Date: "2024-03-15", Label: "signature"}},
		Amounts:     []analysis.Amount{{Value: 2500, Currency: "BRL", Label: "monthly rent"}},
		Sensitivity: "personal", SuggestedName: "rental-contract-2024.pdf", Model: "fake-chat", UpdatedAt: a.UpdatedAt,
	}
	if !reflect.DeepEqual(a, want) || a.UpdatedAt.IsZero() {
		t.Errorf("got  %+v\nwant %+v", a, want)
	}
	d, _, _ := st.Details(ctx, node.ID)
	if d.Confidence != 0.9 || len(d.UserFields) != 0 || d.PipelineVersion != 1 {
		t.Errorf("details = %+v", d)
	}
	if log := env.ChangesSince(t, head); len(log) != 1 || log[0].Op != changes.AnalysisChanged || log[0].NodeID != node.ID {
		t.Errorf("change log = %+v", log)
	}
}

func TestUserCorrectionsSurviveReanalysis(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	st := analysis.NewStore(env.Store)
	node, v := env.AddFile(t, "contrato.pdf", []byte("%PDF"))
	save(t, env, st, node, v, sample("legal"))

	d, err := st.Correct(ctx, env.SpaceID, node.ID, v.ID, analysis.Correction{
		Title: strp("Contrato do apê da praia"), Category: strp("home"), SuggestedName: strp(""),
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"category", "suggested_name", "title"}; !slices.Equal(d.UserFields, want) {
		t.Errorf("UserFields = %v, want %v", d.UserFields, want)
	}

	again := sample("finance")
	again.Title, again.Summary, again.SuggestedName = "Model title", "A new summary.", "new-name.pdf"
	save(t, env, st, node, v, again)
	a, _, _ := st.Get(ctx, node.ID)
	if a.Title != "Contrato do apê da praia" || a.Category != "home" || a.SuggestedName != "" {
		t.Errorf("corrections were overwritten: %+v", a)
	}
	if a.Summary != "A new summary." {
		t.Errorf("an uncorrected field must follow the model: %q", a.Summary)
	}
}

func TestCorrectBeforeAnyAnalysis(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	st := analysis.NewStore(env.Store)
	node, v := env.AddFile(t, "recibo.jpg", []byte("jpg"))
	if _, err := st.Correct(ctx, env.SpaceID, node.ID, v.ID, analysis.Correction{DocType: strp("receipt")}); err != nil {
		t.Fatal(err)
	}
	a, found, _ := st.Get(ctx, node.ID)
	if !found || a.DocType != "receipt" || a.VersionID != v.ID || a.Title != "" || a.Model != "" {
		t.Errorf("got %+v found=%v", a, found)
	}
}

func TestCorrectValidation(t *testing.T) {
	env := ingesttest.New(t)
	st := analysis.NewStore(env.Store)
	node, v := env.AddFile(t, "a.pdf", []byte("%PDF"))
	cases := []struct {
		c    analysis.Correction
		code string
	}{
		{analysis.Correction{}, "empty_correction"},
		{analysis.Correction{Category: strp("nope")}, "unknown_category"},
		{analysis.Correction{Title: strp(strings.Repeat("é", 201))}, "field_too_long"},
		{analysis.Correction{DocType: strp(strings.Repeat("x", 81))}, "field_too_long"},
		{analysis.Correction{SuggestedName: strp("other.pdf")}, "invalid_suggested_name"},
	}
	for _, tc := range cases {
		_, err := st.Correct(context.Background(), env.SpaceID, node.ID, v.ID, tc.c)
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Kind != apperr.Invalid || ae.Code != tc.code {
			t.Errorf("%+v: err = %v, want invalid %s", tc.c, err, tc.code)
		}
	}
}

func TestDetailsMany(t *testing.T) {
	env := ingesttest.New(t)
	st := analysis.NewStore(env.Store)
	n1, v1 := env.AddFile(t, "1.pdf", []byte("1"))
	n2, v2 := env.AddFile(t, "2.pdf", []byte("2"))
	n3, _ := env.AddFile(t, "3.pdf", []byte("3"))
	save(t, env, st, n1, v1, sample("legal"))
	save(t, env, st, n2, v2, sample("finance"))
	got, err := st.DetailsMany(context.Background(), []uuid.UUID{n1.ID, n2.ID, n3.ID})
	if err != nil || len(got) != 2 || got[n1.ID].Category != "legal" || got[n2.ID].Category != "finance" {
		t.Errorf("got %+v, %v", got, err)
	}
}

func TestFirstCorrectionSortsUserFields(t *testing.T) {
	env := ingesttest.New(t)
	st := analysis.NewStore(env.Store)
	node, v := env.AddFile(t, "a.pdf", []byte("%PDF"))
	d, err := st.Correct(context.Background(), env.SpaceID, node.ID, v.ID, analysis.Correction{Title: strp("T"), Category: strp("legal")})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"category", "title"}; !slices.Equal(d.UserFields, want) {
		t.Errorf("UserFields = %v, want %v", d.UserFields, want)
	}
}

func TestSaveModelKeepsTheResultOfALaterRun(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	st := analysis.NewStore(env.Store)
	node, v := env.AddFile(t, "a.pdf", []byte("%PDF"))
	later, earlier := sample("legal"), sample("finance")
	later.Started = time.Date(2026, 11, 23, 12, 0, 1, 0, time.UTC)
	earlier.Started = later.Started.Add(-time.Second)
	save(t, env, st, node, v, later)
	err := env.Store.InTx(ctx, func(tx pgx.Tx, _ *db.Queries) error {
		_, err := st.SaveModel(ctx, tx, env.SpaceID, node.ID, v.ID, earlier)
		return err
	})
	if !errors.Is(err, analysis.ErrStale) {
		t.Errorf("err = %v, want ErrStale for a run that began earlier", err)
	}
	if a, _, _ := st.Get(ctx, node.ID); a.Category != "legal" {
		t.Errorf("category = %q, want the later run's", a.Category)
	}
	unknown := sample("home") // no start: written as before
	save(t, env, st, node, v, unknown)
	if a, _, _ := st.Get(ctx, node.ID); a.Category != "home" {
		t.Errorf("category = %q after a result without a start", a.Category)
	}
}

func TestCorrectDropsNULs(t *testing.T) {
	env := ingesttest.New(t)
	st := analysis.NewStore(env.Store)
	node, v := env.AddFile(t, "a.pdf", []byte("%PDF"))
	d, err := st.Correct(context.Background(), env.SpaceID, node.ID, v.ID, analysis.Correction{Title: strp("Meu\x00 contrato")})
	if err != nil || d.Title != "Meu contrato" {
		t.Errorf("correction = %+v, %v", d, err)
	}
	cats, err := st.ReplaceTaxonomy(context.Background(), []analysis.Category{{Key: "other", Label: "Out\x00ros"}})
	if err != nil || cats[0].Label != "Outros" {
		t.Errorf("taxonomy = %+v, %v", cats, err)
	}
}
