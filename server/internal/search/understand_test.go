// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/index/indextest"
	"github.com/syvoray/sfm/server/internal/search"
)

// switchAI turns query understanding on or off, counts chat calls and can hold each one until its deadline.
type switchAI struct {
	search.AI
	on    bool
	stall bool
	chats atomic.Int32
}

func (s *switchAI) QueryUnderstandingEnabled() bool { return s.on }

func (s *switchAI) Chat(ctx context.Context, role ai.Role, req ai.ChatRequest) (ai.ChatResponse, error) {
	s.chats.Add(1)
	if s.stall {
		<-ctx.Done()
		return ai.ChatResponse{}, ctx.Err()
	}
	return s.AI.Chat(ctx, role, req)
}

func (w *world) withAI(a search.AI, opts search.Options) *search.Service {
	return search.New(search.Deps{Qdrant: w.Qdrant, Index: index.NewCatalog(w.Store.Queries(), w.Prefix, nil), AI: a,
		Files: w.files, Queries: w.Store.Queries(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, opts)
}

func TestUnderstandingAppliesInferredFilters(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	photo := w.add(t, indextest.CorpusFile{Name: "praia.jpg", MediaKind: "image", Texts: []string{"ferias na praia"}})
	w.add(t, indextest.CorpusFile{Name: "praia.txt", Texts: []string{"ferias na praia"}})
	w.Fake.Script("only-images", `{"media_kinds":["image"]}`)
	res, err := w.withAI(&switchAI{AI: w.AI, on: true}, search.Options{}).Search(ctx, w.user,
		search.Request{Query: "ferias praia FAKE:only-images"})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(ids(res.Hits), []uuid.UUID{photo}) || !slices.Equal(res.Inferred.MediaKinds, []string{"image"}) ||
		!slices.Equal(res.Applied.MediaKinds, []string{"image"}) {
		t.Errorf("hits %v, inferred %+v, applied %+v", ids(res.Hits), res.Inferred, res.Applied)
	}
	if _, ok := res.Timings["understand"]; !ok {
		t.Errorf("timings = %v", res.Timings)
	}
}

func TestUnderstandingYieldsToExplicitFiltersAndSwitches(t *testing.T) {
	ctx := context.Background()
	w := newWorld(t, search.Options{})
	doc := w.add(t, indextest.CorpusFile{Name: "praia.txt", Texts: []string{"ferias na praia"}})
	w.Fake.Script("only-images", `{"media_kinds":["image"]}`)
	on := &switchAI{AI: w.AI, on: true}
	res, err := w.withAI(on, search.Options{}).Search(ctx, w.user, search.Request{Query: "ferias praia FAKE:only-images",
		Filters: search.Filters{MediaKinds: []string{"document"}}})
	if err != nil || !slices.Equal(ids(res.Hits), []uuid.UUID{doc}) || len(res.Inferred.MediaKinds) != 0 {
		t.Errorf("explicit filter: hits %v, inferred %+v, %v", ids(res.Hits), res.Inferred, err)
	}
	res, err = w.withAI(on, search.Options{}).Search(ctx, w.user, search.Request{Query: "ferias praia FAKE:only-images", SkipUnderstanding: true})
	if err != nil || !slices.Equal(ids(res.Hits), []uuid.UUID{doc}) || len(res.Inferred.MediaKinds) != 0 || on.chats.Load() != 1 {
		t.Errorf("skipped: hits %v, inferred %+v, %d chats, %v", ids(res.Hits), res.Inferred, on.chats.Load(), err)
	}
	off := &switchAI{AI: w.AI}
	if _, err := w.withAI(off, search.Options{}).Search(ctx, w.user, search.Request{Query: "ferias praia"}); err != nil || off.chats.Load() != 0 {
		t.Errorf("switch off: %d chat calls, %v", off.chats.Load(), err)
	}
}

func TestUnderstandingDeadline(t *testing.T) {
	w := newWorld(t, search.Options{})
	doc := w.add(t, indextest.CorpusFile{Name: "praia.txt", Texts: []string{"ferias na praia"}})
	slow := &switchAI{AI: w.AI, on: true, stall: true}
	start := time.Now()
	res, err := w.withAI(slow, search.Options{UnderstandTimeout: 200 * time.Millisecond}).Search(context.Background(), w.user,
		search.Request{Query: "ferias praia"})
	if err != nil || !slices.Equal(ids(res.Hits), []uuid.UUID{doc}) || len(res.Degraded) != 0 {
		t.Errorf("hits %v, degraded %+v, %v; a late answer is simply ignored", ids(res.Hits), res.Degraded, err)
	}
	if d := time.Since(start); d > 2*time.Second || slow.chats.Load() != 1 {
		t.Errorf("a stalled chat held the search for %v (%d calls)", d, slow.chats.Load())
	}
}
