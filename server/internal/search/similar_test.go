// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/fakeai"
	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/index/indextest"
	"github.com/syvoray/sfm/server/internal/search"
)

func TestSimilar(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	recipe := func(name, text string, space uuid.UUID, noDense bool) uuid.UUID {
		return w.add(t, indextest.CorpusFile{Space: space, Name: name, Category: "receitas", Tags: []string{"bolo"},
			Texts: []string{text}, NoDense: noDense})
	}
	cenoura := recipe("receita-bolo-cenoura.txt", "bolo de cenoura com chocolate", uuid.Nil, false)
	laranja := recipe("receita-bolo-laranja.txt", "bolo de laranja", uuid.Nil, false)
	contrato := w.add(t, indextest.CorpusFile{Name: "contrato.pdf", Texts: []string{"reajuste anual"}})
	alheio := recipe("receita-bolo-milho.txt", "bolo de milho", w.OtherSpace, false)

	res, err := w.svc.Similar(ctx, w.user, cenoura, 10)
	if err != nil {
		t.Fatal(err)
	}
	got := ids(res.Hits)
	if !slices.Equal(got, []uuid.UUID{laranja}) || len(res.Hits[0].Matches) != 0 || res.Hits[0].File.ID != laranja {
		t.Errorf("similar to cenoura = %v; want laranja only (not itself, not %s below the cut-off, not %s of another space)",
			got, contrato, alheio)
	}
	fresh := recipe("receita-bolo-fuba.txt", "bolo de fuba", uuid.Nil, true)
	res, err = w.svc.Similar(ctx, w.user, fresh, 10)
	if err != nil || !hasCode(res.Degraded, search.DegradedDense) || !slices.Contains(ids(res.Hits), cenoura) {
		t.Errorf("without a card vector yet: %v, %+v, %v", ids(res.Hits), res.Degraded, err)
	}
	var ae *apperr.Error
	if _, err := w.svc.Similar(ctx, w.user, alheio, 10); !errors.As(err, &ae) || ae.Kind != apperr.NotFound {
		t.Errorf("a file of another space: %v", err)
	}
}

// The neighbours come from the spaces the caller reads: the index keeps the others out, whatever the
// hydration would let through.
func TestSimilarFiltersSpacesInTheIndex(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	w.files.open = true
	recipe := func(name string, space uuid.UUID) uuid.UUID {
		return w.add(t, indextest.CorpusFile{Space: space, Name: name, Category: "receitas", Tags: []string{"bolo"}, Texts: []string{"bolo de cenoura"}})
	}
	mine := recipe("receita-bolo.txt", uuid.Nil)
	twin := recipe("receita-bolo-2.txt", uuid.Nil)
	recipe("receita-bolo-alheia.txt", w.OtherSpace)
	res, err := w.svc.Similar(ctx, w.user, mine, 10)
	if err != nil || !slices.Equal(ids(res.Hits), []uuid.UUID{twin}) {
		t.Errorf("similar = %v, %v; want %s only", ids(res.Hits), err, twin)
	}
}

// Before its first embedding model, an install has a sparse-only active target: its files collection
// has no card vector at all, so Similar asks Qdrant for the sparse one alone and declares
// embed_unavailable.
func TestSimilarOnASparseOnlyTarget(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	svc, _ := fakeai.NewService(t, e.Store)
	if err := svc.Unbind(ctx, ai.RoleEmbed); err != nil {
		t.Fatal(err)
	}
	m := index.NewManager(index.Deps{Store: e.Store, Qdrant: e.Qdrant, AI: svc, Source: e.Source, Changes: e.Changes,
		Logger: slog.New(slog.DiscardHandler)}, index.Config{Prefix: e.Prefix})
	if active, err := m.EnsureActive(ctx); err != nil || active.HasModel() {
		t.Fatalf("active target = %+v, %v; want a sparse-only one", active, err)
	}
	user := auth.Principal{UserID: uuid.New(), Role: auth.RoleUser}
	ff := &fakeFiles{spaces: map[uuid.UUID][]uuid.UUID{user.UserID: {e.Space}}, nodes: map[uuid.UUID]uuid.UUID{}, hidden: map[uuid.UUID]bool{}}
	var recipes []uuid.UUID
	for _, name := range []string{"receita-bolo-cenoura.txt", "receita-bolo-laranja.txt"} {
		d := e.AddFile(t, uuid.Nil, name, "bolo")
		e.Changes.Append(e.Space, d.NodeID, changes.NodeCreated)
		ff.nodes[d.NodeID] = e.Space
		recipes = append(recipes, d.NodeID)
	}
	if _, err := m.Syncer().SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}
	s := search.New(search.Deps{Qdrant: e.Qdrant, Index: m.Catalog(), AI: svc, Files: ff, Queries: e.Store.Queries(),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, search.Options{})
	res, err := s.Similar(ctx, user, recipes[0], 10)
	if err != nil || !slices.Equal(ids(res.Hits), recipes[1:]) || !hasCode(res.Degraded, search.DegradedEmbed) {
		t.Errorf("similar = %v, %+v, %v; want %s by its terms, with embed_unavailable", ids(res.Hits), res.Degraded, err, recipes[1])
	}
}
