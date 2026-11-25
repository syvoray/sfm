// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/index/indextest"
	"github.com/syvoray/sfm/server/internal/notes"
	"github.com/syvoray/sfm/server/internal/search"
)

func TestSearchUsesTheRerankOrder(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	weak := w.add(t, indextest.CorpusFile{Name: "a.txt", Texts: []string{"budget budget budget budget budget"}})
	strong := w.add(t, indextest.CorpusFile{Name: "kitchen-renovation.txt", Texts: []string{"budget for the kitchen renovation"}})
	res, err := w.svc.Search(ctx, w.user, search.Request{Query: "budget kitchen renovation"})
	if err != nil {
		t.Fatal(err)
	}
	if got := ids(res.Hits); len(got) != 2 || got[0] != strong || got[1] != weak {
		t.Fatalf("hits = %v; want the reranker's order", got)
	}
	if res.Hits[0].Score != 1 || math.Abs(res.Hits[1].Score-1.0/3) > 1e-9 {
		t.Errorf("scores = %v, %v; want the reranker's (1 and 1/3 with the fake)", res.Hits[0].Score, res.Hits[1].Score)
	}
}

func TestSearchCutOffAndRerankOutage(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	match := w.add(t, indextest.CorpusFile{Name: "kitchen.txt", Texts: []string{"budget for the kitchen renovation"}})
	unrelated := w.add(t, indextest.CorpusFile{Name: "beach.txt", Texts: []string{"holiday photos at the beach"}})
	res, err := w.svc.Search(ctx, w.user, search.Request{Query: "budget kitchen renovation"})
	if err != nil || !slices.Equal(ids(res.Hits), []uuid.UUID{match}) {
		t.Fatalf("hits = %v, %v; the unrelated file is below the calibrated cut-off", ids(res.Hits), err)
	}
	w.Fake.Down(ai.RoleRerank, true)
	res, err = w.svc.Search(ctx, w.user, search.Request{Query: "budget kitchen renovation"})
	if err != nil || !hasCode(res.Degraded, search.DegradedRerank) || !slices.Contains(ids(res.Hits), unrelated) {
		t.Errorf("without rerank: %v, %+v, %v; want fusion order with no cut-off and the notice", ids(res.Hits), res.Degraded, err)
	}
}

// rerankCap is the AI layer with a reranker that scores at most max documents per call, as P04 reports
// for rerank-llm (30); it records the size of every Rerank call.
type rerankCap struct {
	search.AI
	max   int
	mu    sync.Mutex
	sizes []int
}

func (r *rerankCap) Limits(role ai.Role) (ai.Limits, bool) {
	if role == ai.RoleRerank {
		return ai.Limits{RerankMaxDocs: r.max}, true
	}
	return r.AI.Limits(role)
}

func (r *rerankCap) Rerank(ctx context.Context, query string, docs []string) (ai.RerankResult, error) {
	r.mu.Lock()
	r.sizes = append(r.sizes, len(docs))
	r.mu.Unlock()
	return r.AI.Rerank(ctx, query, docs)
}

// Spec §13.2: the rerank candidates are SFM_SEARCH_RERANK_CANDIDATES, capped by what the bound reranker
// scores per call (Limits(ai.RoleRerank).RerankMaxDocs, contract §4.10).
func TestSearchCapsTheCandidatesAtTheRerankerLimit(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	for i := range 5 {
		w.add(t, indextest.CorpusFile{Name: fmt.Sprintf("orcamento-%d.txt", i), Texts: []string{"orcamento da reforma"}})
	}
	capped := &rerankCap{AI: w.AI, max: 3}
	svc := search.New(search.Deps{Qdrant: w.Qdrant, Index: index.NewCatalog(w.Store.Queries(), w.Prefix, nil), AI: capped,
		Files: w.files, Queries: w.Store.Queries(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, search.Options{})
	res, err := svc.Search(ctx, w.user, search.Request{Query: "orcamento reforma"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(capped.sizes, []int{3}) || len(res.Hits) == 0 || len(res.Hits) > 3 {
		t.Errorf("rerank calls %v, %d hits; want one call with the 3 candidates the reranker accepts", capped.sizes, len(res.Hits))
	}
}

// rerankDocs is the AI layer recording the documents of every Rerank call.
type rerankDocs struct {
	search.AI
	mu   sync.Mutex
	docs []string
}

func (r *rerankDocs) Rerank(ctx context.Context, query string, docs []string) (ai.RerankResult, error) {
	r.mu.Lock()
	r.docs = append(r.docs, docs...)
	r.mu.Unlock()
	return r.AI.Rerank(ctx, query, docs)
}

// A card passage is the whole card, notes included (up to index.CardMaxRunes runes). The reranker
// reads it whole; a hit shows a bounded part of it, on the first page as on the pages of its pool.
func TestLongPassagesAreCutAfterTheRerank(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	note := "orcamento " + strings.TrimSpace(strings.Repeat("planilha ", 1000))
	for i := range 3 {
		id := w.add(t, indextest.CorpusFile{Name: fmt.Sprintf("f%d.txt", i)})
		d := w.Source.Get(id)
		d.Notes = []notes.Note{{ID: uuid.New(), NodeID: id, AuthorID: uuid.New(), Kind: notes.KindText, Text: note,
			CreatedAt: time.Now(), UpdatedAt: time.Now()}}
		w.Source.Put(d)
		w.Changes.Append(d.SpaceID, id, changes.NotesChanged)
	}
	if _, err := w.Manager.Syncer().SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}
	for more := true; more; {
		var err error
		if more, err = w.Manager.Backfill().RunOnce(ctx, w.Active.ID, time.Minute); err != nil {
			t.Fatal(err)
		}
	}
	rec := &rerankDocs{AI: w.AI}
	svc := w.withAI(rec, search.Options{})
	res, err := svc.Search(ctx, w.user, search.Request{Query: "orcamento planilha", Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(rec.docs, func(d string) bool { return strings.Contains(d, note) }) {
		t.Error("the reranker must read the whole card, notes included")
	}
	var shown []int
	for {
		for _, h := range res.Hits {
			for _, m := range h.Matches {
				shown = append(shown, len(m.Text))
				if len(m.Text) > search.MatchTextMaxBytes || !utf8.ValidString(m.Text) || !strings.HasPrefix(m.Text, "f") {
					t.Errorf("a match of %d bytes (%.30q…); want the start of the card within %d bytes", len(m.Text), m.Text, search.MatchTextMaxBytes)
				}
			}
		}
		if res.NextCursor == "" {
			break
		}
		if res, err = svc.Search(ctx, w.user, search.Request{Cursor: res.NextCursor, Limit: 1}); err != nil {
			t.Fatal(err)
		}
	}
	if len(shown) != 3 {
		t.Errorf("matches shown on the pages: %v; want one card per file", shown)
	}
}

func TestSearchPagesThroughThePool(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	for _, month := range []string{"janeiro", "fevereiro", "marco", "abril", "maio"} {
		w.add(t, indextest.CorpusFile{Name: month + ".txt", Texts: []string{"relatorio mensal de " + month}})
	}
	seen := map[uuid.UUID]bool{}
	var sizes []int
	req := search.Request{Query: "relatorio mensal", Limit: 2}
	for page := 0; page < 5; page++ {
		res, err := w.svc.Search(ctx, w.user, req)
		if err != nil {
			t.Fatal(err)
		}
		sizes = append(sizes, len(res.Hits))
		for _, h := range res.Hits {
			if seen[h.NodeID] {
				t.Errorf("file %s came twice", h.NodeID)
			}
			seen[h.NodeID] = true
		}
		if page > 0 {
			if _, ok := res.Timings["embed"]; ok || res.Timings["hydrate"] == 0 && res.Timings["total"] == 0 {
				t.Errorf("a cursor page must only hydrate: %v", res.Timings)
			}
		}
		if res.NextCursor == "" {
			break
		}
		req = search.Request{Cursor: res.NextCursor, Limit: 2}
	}
	if !slices.Equal(sizes, []int{2, 2, 1}) || len(seen) != 5 {
		t.Errorf("pages = %v, files = %d", sizes, len(seen))
	}
}

func TestSearchFillsAPageWhenHydrationDropsHits(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	for _, n := range []string{"a", "b", "c", "d"} {
		w.add(t, indextest.CorpusFile{Name: n + ".txt", Texts: []string{"nota fiscal " + n}})
	}
	all, _ := w.svc.Search(ctx, w.user, search.Request{Query: "nota fiscal", Limit: 4})
	if len(all.Hits) != 4 {
		t.Fatalf("hits = %d", len(all.Hits))
	}
	w.files.hidden[all.Hits[1].NodeID] = true
	res, err := w.svc.Search(ctx, w.user, search.Request{Query: "nota fiscal", Limit: 2})
	if err != nil || !slices.Equal(ids(res.Hits), []uuid.UUID{all.Hits[0].NodeID, all.Hits[2].NodeID}) {
		t.Errorf("hits = %v, %v; the page must be filled from the rest of the pool", ids(res.Hits), err)
	}
}

func TestCursorFromAnotherUserIsInvalid(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	for _, n := range []string{"a", "b", "c"} {
		w.add(t, indextest.CorpusFile{Name: n + ".txt", Texts: []string{"extrato bancario " + n}})
	}
	res, err := w.svc.Search(ctx, w.user, search.Request{Query: "extrato bancario", Limit: 1})
	if err != nil || res.NextCursor == "" {
		t.Fatalf("first page: %v, cursor %q", err, res.NextCursor)
	}
	intruder := auth.Principal{UserID: uuid.New(), Role: auth.RoleUser}
	w.files.spaces[intruder.UserID] = []uuid.UUID{w.Space}
	_, err = w.svc.Search(ctx, intruder, search.Request{Cursor: res.NextCursor})
	var ae *apperr.Error
	if !errors.As(err, &ae) || ae.Kind != apperr.Invalid || ae.Code != "cursor_invalid" {
		t.Errorf("another user's cursor: %v", err)
	}
}

func TestTamperedCursorIsInvalid(t *testing.T) {
	w := newWorld(t, search.Options{})
	forged := base64.RawURLEncoding.EncodeToString([]byte(`{"p":"ffffffffffffffffffffffffffffffff","o":0}`))
	for _, c := range []string{"garbage", forged} {
		_, err := w.svc.Search(context.Background(), w.user, search.Request{Cursor: c})
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Code != "cursor_invalid" {
			t.Errorf("cursor %q: %v", c, err)
		}
	}
}

// The contract bounds a cursor to 512 characters (SearchRequest.cursor): a longer one is refused,
// even one that decodes and names a live pool.
func TestCursorLongerThanTheContractIsInvalid(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	for _, n := range []string{"a", "b"} {
		w.add(t, indextest.CorpusFile{Name: n + ".txt", Texts: []string{"extrato bancario " + n}})
	}
	res, err := w.svc.Search(ctx, w.user, search.Request{Query: "extrato bancario", Limit: 1})
	if err != nil || res.NextCursor == "" {
		t.Fatalf("first page: %v, cursor %q", err, res.NextCursor)
	}
	raw, err := base64.RawURLEncoding.DecodeString(res.NextCursor)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(raw, &fields); err != nil {
		t.Fatal(err)
	}
	var within, beyond string // the same cursor with an unknown field, at 512 characters and past them
	for n := 0; beyond == ""; n++ {
		fields["pad"] = strings.Repeat("x", n)
		b, err := json.Marshal(fields)
		if err != nil {
			t.Fatal(err)
		}
		if c := base64.RawURLEncoding.EncodeToString(b); len(c) <= 512 {
			within = c
		} else {
			beyond = c
		}
	}
	if res, err := w.svc.Search(ctx, w.user, search.Request{Cursor: within}); err != nil || len(res.Hits) != 1 {
		t.Errorf("a cursor of %d characters: %d hits, %v", len(within), len(res.Hits), err)
	}
	var ae *apperr.Error
	if _, err := w.svc.Search(ctx, w.user, search.Request{Cursor: beyond}); !errors.As(err, &ae) || ae.Code != "cursor_invalid" {
		t.Errorf("a cursor of %d characters: %v; want cursor_invalid", len(beyond), err)
	}
}

func TestStrictModeTurnsDegradationInto503(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{Strict: true})
	w.add(t, indextest.CorpusFile{Name: "a.txt", Texts: []string{"budget"}})
	if _, err := w.svc.Search(ctx, w.user, search.Request{Query: "budget"}); err != nil {
		t.Fatalf("nothing is degraded yet: %v", err)
	}
	w.Fake.Down(ai.RoleRerank, true)
	var ae *apperr.Error
	if _, err := w.svc.Search(ctx, w.user, search.Request{Query: "budget"}); !errors.As(err, &ae) || ae.Kind != apperr.Unavailable || ae.Code != "search_degraded" {
		t.Errorf("Search: %v", err)
	}
	if _, _, err := w.svc.Passages(ctx, w.user, "budget", nil, search.Filters{}, 5); !errors.As(err, &ae) || ae.Code != "search_degraded" {
		t.Errorf("Passages: %v", err)
	}
}

func TestPassagesReturnsTheBestPassagesAcrossFiles(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	a := w.add(t, indextest.CorpusFile{Name: "a.txt", Texts: []string{"budget kitchen renovation plan", "kitchen tiles budget", "renovation"}})
	w.add(t, indextest.CorpusFile{Name: "beach.txt", Texts: []string{"holiday photos"}})
	hidden := w.add(t, indextest.CorpusFile{Name: "copy.txt", Texts: []string{"budget kitchen renovation plan"}})
	w.files.hidden[hidden] = true
	ps, degraded, err := w.svc.Passages(ctx, w.user, "budget kitchen renovation", nil, search.Filters{}, 2)
	if err != nil || len(degraded) != 0 || len(ps) != 2 {
		t.Fatalf("Passages = %+v, %+v, %v", ps, degraded, err)
	}
	for i, p := range ps {
		if p.NodeID != a || p.FileName != "a.txt" || p.Kind != "content" || (i > 0 && p.Score > ps[i-1].Score) {
			t.Errorf("passage %d = %+v", i, p)
		}
	}
}

func TestFirstPageTimings(t *testing.T) {
	w := newWorld(t, search.Options{})
	w.add(t, indextest.CorpusFile{Name: "a.txt", Texts: []string{"budget"}})
	res, err := w.svc.Search(context.Background(), w.user, search.Request{Query: "budget"})
	if err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"embed", "retrieve", "rerank", "hydrate", "total"} {
		if _, ok := res.Timings[k]; !ok {
			t.Errorf("timing %q missing: %v", k, res.Timings)
		}
	}
}
