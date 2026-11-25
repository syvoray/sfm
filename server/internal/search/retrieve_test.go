// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/qdrant/go-client/qdrant"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/index/indextest"
	"github.com/syvoray/sfm/server/internal/search"
	"github.com/syvoray/sfm/server/internal/store/db"
)

func TestSearchFindsByContentAndByName(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	// Plain lowercase words: the fake reranker's tokenization is not part of the contract.
	contrato := w.add(t, indextest.CorpusFile{Name: "contrato-aluguel.pdf", Texts: []string{"clausula cinco o reajuste anual do aluguel sera pelo indice geral"}})
	ferias := w.add(t, indextest.CorpusFile{Name: "ferias-praia.jpg", MediaKind: "image", Texts: []string{"fotos de ferias na praia ao por do sol"}})
	for query, want := range map[string]uuid.UUID{"reajuste aluguel": contrato, "indice geral": contrato, "ferias praia": ferias} {
		res, err := w.svc.Search(ctx, w.user, search.Request{Query: query})
		if err != nil {
			t.Fatalf("%q: %v", query, err)
		}
		if len(res.Hits) == 0 || res.Hits[0].NodeID != want {
			t.Errorf("%q: hits %v, want %s first", query, ids(res.Hits), want)
			continue
		}
		if res.Hits[0].File.ID != want || len(res.Hits[0].Matches) == 0 {
			t.Errorf("%q: hit = %+v", query, res.Hits[0])
		}
	}
}

func TestSearchOnlyReturnsReadableLiveFiles(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	mine := w.add(t, indextest.CorpusFile{Name: "orcamento.txt", Texts: []string{"orcamento da reforma"}})
	other := w.add(t, indextest.CorpusFile{Space: w.OtherSpace, Name: "orcamento-alheio.txt", Texts: []string{"orcamento da reforma"}})
	trashed := w.add(t, indextest.CorpusFile{Name: "orcamento-velho.txt", Texts: []string{"orcamento da reforma"}, Trashed: true})
	hidden := w.add(t, indextest.CorpusFile{Name: "orcamento-sumido.txt", Texts: []string{"orcamento da reforma"}})
	w.files.hidden[hidden] = true
	res, err := w.svc.Search(ctx, w.user, search.Request{Query: "orcamento reforma"})
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(res.Hits); !slices.Equal(got, []uuid.UUID{mine}) {
		t.Errorf("hits = %v; want only %s (other space %s, trashed %s, hidden %s)", got, mine, other, trashed, hidden)
	}
	res, _ = w.svc.Search(ctx, w.user, search.Request{Query: "orcamento reforma", SpaceIDs: []uuid.UUID{w.OtherSpace}})
	if len(res.Hits) != 0 {
		t.Errorf("asking for a space one cannot read gives nothing: %v", ids(res.Hits))
	}
}

func TestSearchFilters(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	docs := w.Folder(t, uuid.Nil, uuid.Nil, "Documentos")
	year := w.Folder(t, uuid.Nil, docs, "2023")
	inside := w.add(t, indextest.CorpusFile{Parent: year, Name: "a.txt", Texts: []string{"vistoria do imovel"},
		CreatedAt: time.Date(2023, 5, 1, 0, 0, 0, 0, time.UTC)})
	video := w.add(t, indextest.CorpusFile{Name: "vistoria.mp4", MediaKind: "video", Texts: []string{"vistoria do imovel"},
		CreatedAt: time.Date(2024, 2, 1, 0, 0, 0, 0, time.UTC)})
	cases := []struct {
		name string
		f    search.Filters
		want []uuid.UUID
	}{
		{"folder at any depth", search.Filters{FolderID: &docs}, []uuid.UUID{inside}},
		{"media kind", search.Filters{MediaKinds: []string{"video"}}, []uuid.UUID{video}},
		{"date range", search.Filters{Date: &search.DateRange{Field: "created_at",
			From: ptr(time.Date(2023, 1, 1, 0, 0, 0, 0, time.UTC)), To: ptr(time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC))}}, []uuid.UUID{inside}},
	}
	for _, tc := range cases {
		res, err := w.svc.Search(ctx, w.user, search.Request{Query: "vistoria imovel", Filters: tc.f})
		if err != nil || !slices.Equal(ids(res.Hits), tc.want) {
			t.Errorf("%s: hits %v, %v; want %v", tc.name, ids(res.Hits), err, tc.want)
		}
	}
}

func TestSearchWithoutEmbedding(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	doc := w.add(t, indextest.CorpusFile{Name: "contrato.pdf", Texts: []string{"reajuste anual"}})
	w.Fake.Down(ai.RoleEmbed, true)
	res, err := w.svc.Search(ctx, w.user, search.Request{Query: "reajuste"})
	if err != nil || !hasCode(res.Degraded, search.DegradedEmbed) {
		t.Fatalf("Search = %+v, %v; want the embed_unavailable notice", res.Degraded, err)
	}
	if !slices.Contains(ids(res.Hits), doc) {
		t.Error("the sparse side alone must still find the file by its terms")
	}
}

func TestSearchQueryWithoutTerms(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	w.add(t, indextest.CorpusFile{Name: "a.txt", Texts: []string{"qualquer coisa"}})
	for _, q := range []string{"o que é?", "???", "🙂🙂"} {
		if _, err := w.svc.Search(ctx, w.user, search.Request{Query: q}); err != nil {
			t.Errorf("%q: %v", q, err)
		}
	}
	w.Fake.Down(ai.RoleEmbed, true)
	// A query not searched before: the vector of "o que é?" is still in the 5-minute cache.
	res, err := w.svc.Search(ctx, w.user, search.Request{Query: "e o que?"})
	if err != nil || len(res.Hits) != 0 || !hasCode(res.Degraded, search.DegradedEmbed) {
		t.Errorf("no terms and no embedding: %+v, %v; want an empty result with the notice", res, err)
	}
}

func TestSearchReportsIncompleteDenseCoverage(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	w.add(t, indextest.CorpusFile{Name: "a.txt", Texts: []string{"um"}})
	w.add(t, indextest.CorpusFile{Name: "b.txt", Texts: []string{"dois"}, NoDense: true})
	res, err := w.svc.Search(ctx, w.user, search.Request{Query: "um"})
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(res.Degraded, func(d search.Degraded) bool { return d.Code == search.DegradedDense })
	if i < 0 || res.Degraded[i].Coverage == nil || *res.Degraded[i].Coverage != 0.5 {
		t.Errorf("degraded = %+v; want dense_incomplete with coverage 0.5", res.Degraded)
	}
}

func TestSearchDuringReindexWithoutTheOldModel(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	w.add(t, indextest.CorpusFile{Name: "a.txt", Texts: []string{"um"}})
	if _, err := w.Manager.StartReindex(ctx, index.ReindexOptions{}); err != nil {
		t.Fatal(err)
	}
	w.Fake.Down(ai.RoleEmbed, true)
	res, err := w.svc.Search(ctx, w.user, search.Request{Query: "um"})
	if err != nil || !hasCode(res.Degraded, search.DegradedReindexing) || hasCode(res.Degraded, search.DegradedEmbed) {
		t.Errorf("degraded = %+v, %v; want reindexing", res.Degraded, err)
	}
}

// The canary check found that the bound model answers differently from the one the active target's
// vectors were made with (dense_blocked): a query embedded now would be compared with vectors of
// another model. The search runs on the terms alone and says so; a strict server refuses it.
func TestSearchOnACanaryBlockedTarget(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	doc := w.add(t, indextest.CorpusFile{Name: "contrato.pdf", Texts: []string{"reajuste anual do aluguel"}})
	if err := w.Store.Queries().SetIndexTargetModelCheck(ctx, db.SetIndexTargetModelCheckParams{
		ID: w.Active.ID, EmbedModelID: w.Active.Model.ID, DenseBlocked: true}); err != nil {
		t.Fatal(err)
	}
	rec := &embedRecorder{AI: w.AI}
	res, err := w.withAI(rec, search.Options{}).Search(ctx, w.user, search.Request{Query: "reajuste aluguel"})
	if err != nil || !slices.Equal(ids(res.Hits), []uuid.UUID{doc}) || !hasCode(res.Degraded, search.DegradedEmbed) {
		t.Errorf("search = %v, %+v, %v; want %s by its terms, with embed_unavailable", ids(res.Hits), res.Degraded, err, doc)
	}
	if got := rec.embedded(); len(got) != 0 {
		t.Errorf("embedded %q; a blocked target's dense side must not be searched", got)
	}
	var ae *apperr.Error
	if _, err := w.withAI(rec, search.Options{Strict: true}).Search(ctx, w.user, search.Request{Query: "reajuste aluguel"}); !errors.As(err, &ae) || ae.Code != "search_degraded" {
		t.Errorf("strict search = %v; want 503 search_degraded", err)
	}
	if _, err := w.Manager.StartReindex(ctx, index.ReindexOptions{}); err != nil {
		t.Fatal(err)
	}
	res, err = w.withAI(rec, search.Options{}).Search(ctx, w.user, search.Request{Query: "reajuste aluguel"})
	if err != nil || !hasCode(res.Degraded, search.DegradedReindexing) || hasCode(res.Degraded, search.DegradedEmbed) {
		t.Errorf("during the reindex: %+v, %v; want reindexing", res.Degraded, err)
	}
}

// Spec §12.1: the admin may reduce the output dimension of a Matryoshka model. The fingerprint changes
// and a reindex follows, but the active target keeps the old size until the swap, so the bound model's
// query vectors no longer fit it. The search runs on the terms with a notice instead of failing, and
// never caches such a vector.
func TestSearchWhileTheModelDimensionIsReduced(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	doc := w.add(t, indextest.CorpusFile{Name: "contrato.pdf", Texts: []string{"reajuste anual do aluguel"}})
	em, ok := w.AI.EmbedModel(ctx)
	if !ok {
		t.Fatal("no embedding model")
	}
	half := em.Dimension / 2
	if _, err := w.AI.UpdateModel(ctx, em.ID, ai.ModelInput{Manual: &catalog.Profile{Embed: &catalog.EmbedProfile{OutputDimension: &half}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.AI.Probe(ctx, em.ID, ai.RoleEmbed); err != nil {
		t.Fatal(err)
	}
	// The fake embedder is not Matryoshka: the first half of its vector is zero for some texts, which
	// the AI layer refuses. Not for this one.
	const query = "reajuste anual do aluguel pelo indice geral"
	rec := &embedRecorder{AI: w.AI}
	svc := w.withAI(rec, search.Options{})
	for i := range 2 {
		res, err := svc.Search(ctx, w.user, search.Request{Query: query})
		if err != nil || !slices.Equal(ids(res.Hits), []uuid.UUID{doc}) || !hasCode(res.Degraded, search.DegradedEmbed) {
			t.Errorf("search %d = %v, %+v, %v; want %s by its terms, with embed_unavailable", i, ids(res.Hits), res.Degraded, err, doc)
		}
	}
	if got := rec.embedded(); len(got) != 2 {
		t.Errorf("embedded %q; a vector that does not fit the active target must not be cached", got)
	}
	if _, err := w.Manager.StartReindex(ctx, index.ReindexOptions{}); err != nil {
		t.Fatal(err)
	}
	res, err := w.withAI(rec, search.Options{}).Search(ctx, w.user, search.Request{Query: query})
	if err != nil || !slices.Equal(ids(res.Hits), []uuid.UUID{doc}) || !hasCode(res.Degraded, search.DegradedReindexing) {
		t.Errorf("during the reindex: %v, %+v, %v; want %s with reindexing", ids(res.Hits), res.Degraded, err, doc)
	}
}

// The query vector cache keys on the text the model reads (NFC, white space collapsed): queries that
// differ by an accent or by case are embedded each on their own, while the same text in another
// Unicode form or with other spacing reuses the vector.
func TestQueryVectorCacheKeepsDistinctQueriesApart(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	w.add(t, indextest.CorpusFile{Name: "familia.txt", Texts: []string{"avó e avô"}})
	rec := &embedRecorder{AI: w.AI}
	svc := w.withAI(rec, search.Options{})
	for _, q := range []string{"avó", "avô", "Avó", "avó", " avó ", "avó  avô", "avó avô"} {
		if _, err := svc.Search(ctx, w.user, search.Request{Query: q}); err != nil {
			t.Fatalf("%q: %v", q, err)
		}
	}
	if got := rec.embedded(); !slices.Equal(got, []string{"avó", "avô", "Avó", "avó  avô"}) {
		t.Errorf("embedded %q; want each distinct text once", got)
	}
}

// swapIndex describes the index as a search that read it just before a swap sees it: the view it
// keeps is stale, a fresh one is next. It records the fresh argument of every call.
type swapIndex struct {
	stale, next index.View
	mu          sync.Mutex
	calls       []bool
}

func (s *swapIndex) View(_ context.Context, fresh bool) (index.View, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, fresh)
	if fresh {
		return s.next, nil
	}
	return s.stale, nil
}

// Qdrant refuses a query vector of the wrong size (InvalidArgument). Right after a swap that is a
// vector of the previous target: the search reads the view again and runs once more when the active
// target's model or size changed, and not otherwise, since the same query would fail the same way.
func TestSearchRunsAgainOnlyAfterASwap(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	m := w.Active.Model
	smaller := w.AddTarget(t, indextest.TargetSpec{State: index.StateBuilding,
		Model: index.Model{ID: m.ID, Family: m.Family, Dimension: m.Dimension / 2, FormatVersion: m.FormatVersion}})
	files, chunks := smaller.FilesCollection, smaller.ChunksCollection
	stale := index.View{Ready: true, Model: m, Coverage: 1, FilesAlias: files, ChunksAlias: chunks} // the aliases moved already
	swapped := index.View{Ready: true, Model: smaller.Model, Coverage: 1, FilesAlias: files, ChunksAlias: chunks}
	qc, queries := countingQdrant(t)
	run := func(idx *swapIndex) error {
		queries.Store(0)
		svc := search.New(search.Deps{Qdrant: qc, Index: idx, AI: w.AI, Files: w.files, Queries: w.Store.Queries(),
			Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, search.Options{})
		_, err := svc.Search(ctx, w.user, search.Request{Query: "reajuste aluguel"})
		return err
	}
	after := &swapIndex{stale: stale, next: swapped}
	if err := run(after); err != nil || queries.Load() != 2 || !slices.Equal(after.calls, []bool{false, true}) {
		t.Errorf("after a swap: %v, %d queries, views read %v; want the query run again for the fresh view", err, queries.Load(), after.calls)
	}
	same := &swapIndex{stale: stale, next: stale}
	var ae *apperr.Error
	if err := run(same); !errors.As(err, &ae) || ae.Code != "index_unavailable" || queries.Load() != 1 {
		t.Errorf("the same model: %v, %d queries; want 503 index_unavailable without running the query again", err, queries.Load())
	}
}

func TestSearchQdrantDownIs503(t *testing.T) {
	w := newWorld(t, search.Options{})
	dead, _ := qdrant.NewClient(&qdrant.Config{Host: "127.0.0.1", Port: 1, SkipCompatibilityCheck: true})
	defer func() { _ = dead.Close() }()
	_, err := w.service(search.Options{}, dead).Search(context.Background(), w.user, search.Request{Query: "um"})
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Kind != apperr.Unavailable || ae.Code != "index_unavailable" {
		t.Errorf("err = %v, want 503 index_unavailable", err)
	}
}

func TestSearchErrors(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	var ae *apperr.Error
	if _, err := w.svc.Search(ctx, w.user, search.Request{Query: "   "}); !errors.As(err, &ae) || ae.Kind != apperr.Invalid || ae.Code != "query_empty" {
		t.Errorf("blank query: %v", err)
	}
	e := indextest.NewEnv(t) // no target at all
	svc := search.New(search.Deps{Qdrant: e.Qdrant, Index: e.Catalog, AI: w.AI, Files: w.files, Queries: e.Store.Queries(),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, search.Options{})
	if _, err := svc.Search(ctx, w.user, search.Request{Query: "um"}); !errors.As(err, &ae) || ae.Code != "index_unavailable" {
		t.Errorf("no active target: %v", err)
	}
}

// Every query to Qdrant is limited to the spaces the user reads: the index keeps the other spaces
// out, whatever the hydration would let through.
func TestSearchFiltersSpacesInTheIndex(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	w.files.open = true
	mine := w.add(t, indextest.CorpusFile{Name: "orcamento.txt", Texts: []string{"orcamento da reforma"}})
	w.add(t, indextest.CorpusFile{Space: w.OtherSpace, Name: "orcamento-alheio.txt", Texts: []string{"orcamento da reforma"}})
	res, err := w.svc.Search(ctx, w.user, search.Request{Query: "orcamento reforma"})
	if err != nil || !slices.Equal(ids(res.Hits), []uuid.UUID{mine}) {
		t.Errorf("hits = %v, %v; want only %s", ids(res.Hits), err, mine)
	}
}

func ptr[T any](v T) *T { return &v }
