// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/fakeai"
	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/index/indextest"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// countingAI counts the texts sent to Embed and can run a hook before answering.
type countingAI struct {
	index.AI
	mu     sync.Mutex
	texts  int
	before func()
}

func (c *countingAI) Embed(ctx context.Context, model uuid.UUID, kind ai.EmbedKind, texts []string, bg bool) ([][]float32, error) {
	c.mu.Lock()
	c.texts += len(texts)
	hook := c.before
	c.before = nil
	c.mu.Unlock()
	if hook != nil {
		hook()
	}
	return c.AI.Embed(ctx, model, kind, texts, bg)
}

func (c *countingAI) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.texts
}

func backfillEnv(t *testing.T) (*indextest.Env, *countingAI, *fakeai.Server, index.Target, *index.Backfill) {
	t.Helper()
	e := indextest.NewEnv(t)
	svc, fake := fakeai.NewService(t, e.Store)
	em, ok := svc.EmbedModel(context.Background())
	if !ok {
		t.Fatal("fakeai binds an embedding model")
	}
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: index.ModelOf(em)})
	counter := &countingAI{AI: svc}
	b := index.NewBackfill(index.BackfillDeps{Store: e.Store, Writer: e.Writer, Source: e.Source, Syncer: e.Syncer,
		Catalog: e.Catalog, AI: counter, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	return e, counter, fake, tg, b
}

func targetByID(t *testing.T, e *indextest.Env, id uuid.UUID) index.Target {
	t.Helper()
	ts, _ := e.Catalog.List(context.Background())
	for _, tg := range ts {
		if tg.ID == id {
			return tg
		}
	}
	t.Fatalf("target %s not found", id)
	return index.Target{}
}

func TestBackfillFillsMissingDenseVectors(t *testing.T) {
	ctx := context.Background()
	e, counter, _, tg, b := backfillEnv(t)
	d := e.AddFile(t, uuid.Nil, "contrato.pdf", "reajuste anual", "multa por atraso")
	e.Reconcile(t, tg, d.NodeID, 1)
	more, err := b.RunOnce(ctx, tg.ID, time.Minute)
	if err != nil || more {
		t.Fatalf("RunOnce = %v, %v", more, err)
	}
	if counter.count() != 3 {
		t.Errorf("texts embedded = %d, want card + 2 chunks", counter.count())
	}
	for id, r := range e.Rows(t, tg.ID, d.NodeID) {
		if r.DenseHash != r.ContentHash || !e.HasDense(t, tg.ChunksCollection, index.VectorDense, id) {
			t.Errorf("point %s has no dense vector: %+v", id, r)
		}
	}
	if !e.HasDense(t, tg.FilesCollection, index.VectorCard, d.NodeID) {
		t.Error("the file point did not get the card vector")
	}
	if c := targetByID(t, e, tg.ID).Coverage(); c != 1 {
		t.Errorf("coverage = %v, want 1", c)
	}
}

func TestBackfillReembedsOnlyTheRenamedCard(t *testing.T) {
	ctx := context.Background()
	e, counter, _, tg, b := backfillEnv(t)
	d := e.AddFile(t, uuid.Nil, "contrato.pdf", "reajuste anual", "multa por atraso")
	e.Reconcile(t, tg, d.NodeID, 1)
	if _, err := b.RunOnce(ctx, tg.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	d = e.Source.Get(d.NodeID)
	d.Name = "contrato-2023.pdf"
	e.Source.Put(d)
	e.Reconcile(t, tg, d.NodeID, 2)
	before := counter.count()
	if _, err := b.RunOnce(ctx, tg.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if n := counter.count() - before; n != 1 {
		t.Errorf("a rename re-embedded %d texts, want only the card", n)
	}
}

func TestBackfillRebuildsStaleCards(t *testing.T) {
	ctx := context.Background()
	e, _, _, tg, b := backfillEnv(t)
	docs := e.AddFolder(t, uuid.Nil, "Documentos")
	f := e.AddFile(t, docs, "f.txt", "texto")
	e.Changes.Append(e.Space, f.NodeID, changes.NodeCreated)
	if _, err := e.Syncer.SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}
	folder := e.Source.Get(docs)
	folder.Name = "Contratos"
	e.Source.Put(folder)
	e.Changes.Append(e.Space, docs, changes.NodeUpdated)
	if _, err := e.Syncer.SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}
	if _, err := b.RunOnce(ctx, tg.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	card := e.Points(t, tg.FilesCollection, f.NodeID)[f.NodeID]["card_text"].GetStringValue()
	if !strings.Contains(card, "/Contratos/f.txt") {
		t.Errorf("card text was not rebuilt: %q", card)
	}
	if stale, _ := e.Store.Queries().ListStaleCards(ctx, db.ListStaleCardsParams{TargetID: tg.ID, MaxRows: 10}); len(stale) != 0 {
		t.Errorf("stale cards left: %v", stale)
	}
	for id, r := range e.Rows(t, tg.ID, f.NodeID) {
		if r.DenseHash != r.ContentHash {
			t.Errorf("point %s still needs a vector", id)
		}
	}
}

func TestBackfillStopsWhenTheModelIsDown(t *testing.T) {
	ctx := context.Background()
	e, counter, fake, tg, b := backfillEnv(t)
	d := e.AddFile(t, uuid.Nil, "a.txt", "um")
	e.Reconcile(t, tg, d.NodeID, 1)
	fake.Down(ai.RoleEmbed, true)
	more, err := b.RunOnce(ctx, tg.ID, time.Minute)
	if _, ok := ai.ParkReason(ai.RoleEmbed, err); !ok || !more {
		t.Fatalf("RunOnce with the model down = %v, %v; want work left and a parkable error", more, err)
	}
	for _, r := range e.Rows(t, tg.ID, d.NodeID) {
		if r.DenseHash != "" {
			t.Errorf("nothing may be marked while the model is down: %+v", r)
		}
	}
	fake.Down(ai.RoleEmbed, false)
	// P04 keeps a model that failed marked failing until a health round sees it answer (spec §9.6).
	if err := counter.AI.(*ai.Service).CheckHealth(ctx); err != nil {
		t.Fatal(err)
	}
	if more, err := b.RunOnce(ctx, tg.ID, time.Minute); err != nil || more {
		t.Errorf("after the model is back: %v, %v", more, err)
	}
}

func TestBackfillSkipsTargetsThatMustNotEmbed(t *testing.T) {
	ctx := context.Background()
	e, counter, _, active, b := backfillEnv(t)
	d := e.AddFile(t, uuid.Nil, "a.txt", "um")
	sparse := e.AddTarget(t, indextest.TargetSpec{State: index.StateBuilding})
	for _, tg := range []index.Target{active, sparse} {
		e.Reconcile(t, tg, d.NodeID, 1)
	}
	if _, err := b.RunOnce(ctx, sparse.ID, time.Minute); err != nil || counter.count() != 0 {
		t.Errorf("sparse-only target: %v, %d texts", err, counter.count())
	}
	if err := e.Store.Queries().SetIndexTargetModelCheck(ctx, db.SetIndexTargetModelCheckParams{
		ID: active.ID, EmbedModelID: active.Model.ID, DenseBlocked: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.RunOnce(ctx, active.ID, time.Minute); err != nil || counter.count() != 0 {
		t.Errorf("blocked target: %v, %d texts", err, counter.count())
	}
}

func TestBackfillDoesNotMarkATextThatChangedMeanwhile(t *testing.T) {
	ctx := context.Background()
	e, counter, _, tg, b := backfillEnv(t)
	d := e.AddFile(t, uuid.Nil, "a.txt", "um")
	e.Reconcile(t, tg, d.NodeID, 1)
	counter.before = func() { // the user renames the file while its card is being embedded
		doc := e.Source.Get(d.NodeID)
		doc.Name = "b.txt"
		e.Source.Put(doc)
		e.Reconcile(t, tg, d.NodeID, 2)
	}
	if _, err := b.RunOnce(ctx, tg.ID, 0); err != nil {
		t.Fatal(err)
	}
	card := e.Rows(t, tg.ID, d.NodeID)[index.CardPointID(d.NodeID)]
	if card.DenseHash == card.ContentHash {
		t.Error("the vector of the old name was recorded as the vector of the new one")
	}
}

// A chunk is cut for the embedding model bound when it was made (P05). After a switch to a model that
// accepts fewer tokens, the input is cut to the chunker's budget for the new limit, never sent whole.
func TestEmbedInputFitsTheChunkerBudget(t *testing.T) {
	text := strings.Repeat("é", 100) // 200 bytes
	if got := index.EmbedInput(text, 0); got != text {
		t.Errorf("unknown limit cut a short text to %d bytes", len(got))
	}
	if got := index.EmbedInput(text, 8192); got != text {
		t.Errorf("a large limit cut the text to %d bytes", len(got))
	}
	got := index.EmbedInput(text, 49) // 3*(49-32) = 51 bytes, back to 50 at a rune boundary
	if got != strings.Repeat("é", 25) {
		t.Errorf("EmbedInput(_, 49) = %d bytes %q", len(got), got)
	}
	if n := pipeline.EstimateTokens(got); n > 49-pipeline.EmbedMarginTokens {
		t.Errorf("the cut input is estimated at %d tokens, over the chunker's budget", n)
	}
	if got := index.EmbedInput(strings.Repeat("x", 300), 20); len(got) != 3*pipeline.MinChunkTokens {
		t.Errorf("a limit under the margin keeps MinChunkTokens: %d bytes", len(got))
	}
	if got := index.EmbedInput(strings.Repeat("日本語", 20000), 0); len(got) != 3*index.EmbedFallbackTokens || !utf8.ValidString(got) {
		t.Errorf("unknown limit: %d bytes, want %d", len(got), 3*index.EmbedFallbackTokens)
	}
}

func TestDenseDeferred(t *testing.T) {
	m1 := index.Model{ID: uuid.New(), Family: "a", Dimension: 4}
	m2 := index.Model{ID: uuid.New(), Family: "b", Dimension: 8}
	active := index.Target{ID: uuid.New(), State: index.StateActive, Model: m1}
	other := index.Target{ID: uuid.New(), State: index.StateBuilding, Model: m2}
	copying := index.Target{ID: uuid.New(), State: index.StateBuilding, Model: m1, CopyFromID: active.ID}
	if !index.DenseDeferred(active, []index.Target{active, other}) {
		t.Error("a target built with another model defers the active target's vectors")
	}
	if index.DenseDeferred(active, []index.Target{active, copying}) || index.DenseDeferred(active, []index.Target{active}) {
		t.Error("nothing to defer when the new target copies from the active one or there is none")
	}
}

// A stale card whose node cannot be indexed leaves the list instead of holding the backfill.
func TestBackfillLetsGoOfACardThatCannotBeBuilt(t *testing.T) {
	ctx := context.Background()
	e, _, _, tg, b := backfillEnv(t)
	docs := e.AddFolder(t, uuid.Nil, "Documentos")
	f := e.AddFile(t, docs, "f.txt", "texto")
	e.Changes.Append(e.Space, f.NodeID, changes.NodeCreated)
	folder := e.Source.Get(docs)
	folder.Name = "Contratos"
	e.Source.Put(folder)
	e.Changes.Append(e.Space, docs, changes.NodeUpdated)
	if _, err := e.Syncer.SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}
	e.Source.FailFor(f.NodeID, errors.New("the analysis document cannot be decoded"))
	more, err := b.RunOnce(ctx, tg.ID, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	if stale, _ := e.Store.Queries().ListStaleCards(ctx, db.ListStaleCardsParams{TargetID: tg.ID, MaxRows: 10}); len(stale) != 0 {
		t.Errorf("stale cards left: %v (more %v)", stale, more)
	}
}

// Rows whose text changed since the syncer saw them wait for it: the backfill does not spin on them
// until its budget runs out, nor counts them as work it can do. The syncer's update brings them
// back (and its OnDenseWork asks for a backfill).
func TestBackfillDoesNotSpinOnOutdatedRows(t *testing.T) {
	ctx := context.Background()
	e, counter, _, tg, b := backfillEnv(t)
	d := e.AddFile(t, uuid.Nil, "a.txt", "um")
	e.Reconcile(t, tg, d.NodeID, 1)
	doc := e.Source.Get(d.NodeID)
	doc.Name, doc.Chunks[0].Text = "b.txt", "dois" // changed in Postgres, not reconciled yet
	e.Source.Put(doc)
	start := time.Now()
	more, err := b.RunOnce(ctx, tg.ID, time.Minute)
	if err != nil || more || counter.count() != 0 {
		t.Errorf("RunOnce = %v, %v, %d texts; want nothing embedded and no work it can do", more, err, counter.count())
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("RunOnce took %v", d)
	}
	e.Reconcile(t, tg, d.NodeID, 2)
	if more, err := b.RunOnce(ctx, tg.ID, time.Minute); err != nil || more || counter.count() != 2 {
		t.Errorf("after the syncer: RunOnce = %v, %v, %d texts; want the card and the chunk embedded", more, err, counter.count())
	}
}

// While a target is being built with another model, the active one gets no new vectors.
func TestBackfillDefersTheActiveTargetDuringAModelChange(t *testing.T) {
	ctx := context.Background()
	e, counter, _, active, b := backfillEnv(t)
	d := e.AddFile(t, uuid.Nil, "a.txt", "um")
	e.Reconcile(t, active, d.NodeID, 1)
	e.AddTarget(t, indextest.TargetSpec{State: index.StateBuilding, Model: index.Model{ID: uuid.New(), Family: "other", Dimension: 8, FormatVersion: "1"}})
	if _, err := b.RunOnce(ctx, active.ID, time.Minute); err != nil || counter.count() != 0 {
		t.Errorf("deferred target: %v, %d texts embedded", err, counter.count())
	}
}

// A target built at a reduced dimension (SFM_EMBED_DIMENSIONS) stores the reduced vectors.
func TestBackfillReducesToTheTargetDimension(t *testing.T) {
	ctx := context.Background()
	e, _, _, full, b := backfillEnv(t)
	if full.Model.Dimension < 4 {
		t.Skipf("the fake model has %d dimensions", full.Model.Dimension)
	}
	reduced := full.Model
	reduced.Dimension = full.Model.Dimension / 2
	if err := e.Store.Queries().SetIndexTargetState(ctx, db.SetIndexTargetStateParams{State: "retiring", ID: full.ID}); err != nil {
		t.Fatal(err)
	}
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: reduced})
	d := e.AddFile(t, uuid.Nil, "a.txt", "um")
	e.Reconcile(t, tg, d.NodeID, 1)
	if more, err := b.RunOnce(ctx, tg.ID, time.Minute); err != nil || more {
		t.Fatalf("RunOnce = %v, %v", more, err)
	}
	got, err := e.Writer.Dense(ctx, tg.ChunksCollection, index.VectorDense, []uuid.UUID{index.CardPointID(d.NodeID)})
	if v := got[index.CardPointID(d.NodeID)]; err != nil || len(v) != reduced.Dimension {
		t.Errorf("card vector of %d dimensions, want %d (%v)", len(v), reduced.Dimension, err)
	}
}

// A target whose canary check failed (dense_blocked) gets no vector, alone as it is.
func TestBackfillBlockedTargetEmbedsNothing(t *testing.T) {
	ctx := context.Background()
	e, counter, _, tg, b := backfillEnv(t)
	d := e.AddFile(t, uuid.Nil, "a.txt", "um")
	e.Reconcile(t, tg, d.NodeID, 1)
	if err := e.Store.Queries().SetIndexTargetModelCheck(ctx, db.SetIndexTargetModelCheckParams{
		ID: tg.ID, EmbedModelID: tg.Model.ID, DenseBlocked: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.RunOnce(ctx, tg.ID, time.Minute); err != nil || counter.count() != 0 {
		t.Errorf("blocked target: %v, %d texts embedded", err, counter.count())
	}
}

// The counts behind the coverage are refreshed by every run.
func TestBackfillRefreshesTheCounts(t *testing.T) {
	ctx := context.Background()
	e, _, _, tg, b := backfillEnv(t)
	d := e.AddFile(t, uuid.Nil, "contrato.pdf", "reajuste anual", "multa por atraso")
	e.Reconcile(t, tg, d.NodeID, 1)
	if _, err := b.RunOnce(ctx, tg.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if got := targetByID(t, e, tg.ID); got.PointsTotal != 3 || got.PointsDense != 3 {
		t.Errorf("counts = %d total, %d dense; want 3 and 3", got.PointsTotal, got.PointsDense)
	}
}

// Qdrant lost the file point of one file and a chunk point of another while Postgres kept their
// rows: the backfill writes those files again and still stores the vectors of the others, instead
// of failing every batch that holds them.
func TestBackfillRewritesPointsQdrantLost(t *testing.T) {
	ctx := context.Background()
	e, counter, _, tg, b := backfillEnv(t)
	var docs []index.FileDoc
	for i := range 4 {
		d := e.AddFile(t, uuid.Nil, fmt.Sprintf("doc%d.txt", i), fmt.Sprintf("texto do documento %d", i))
		e.Reconcile(t, tg, d.NodeID, int64(i+1))
		docs = append(docs, d)
	}
	if err := e.Writer.Delete(ctx, tg.FilesCollection, []uuid.UUID{docs[0].NodeID}); err != nil {
		t.Fatal(err)
	}
	if err := e.Writer.Delete(ctx, tg.ChunksCollection, []uuid.UUID{docs[1].Chunks[0].ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := b.RunOnce(ctx, tg.ID, time.Minute); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	for _, d := range docs {
		for id, r := range e.Rows(t, tg.ID, d.NodeID) {
			if r.DenseHash != r.ContentHash || !e.HasDense(t, tg.ChunksCollection, index.VectorDense, id) {
				t.Errorf("%s: point %s has no vector: %+v", d.Name, id, r)
			}
		}
		if !e.HasDense(t, tg.FilesCollection, index.VectorCard, d.NodeID) {
			t.Errorf("%s: the file point has no card vector", d.Name)
		}
	}
	if n := counter.count(); n != 8 {
		t.Errorf("%d texts embedded, want 8: the vectors of the repaired points are stored, not computed again", n)
	}
}

// Rows that cannot be embedded now (an unreadable file, a text that changed in a change the syncer
// skipped) go behind the other work instead of heading every batch for good, and they are not
// work that keeps the backfill running.
func TestBackfillPutsRowsItCannotEmbedBehindTheRest(t *testing.T) {
	ctx := context.Background()
	e, _, _, tg, b := backfillEnv(t)
	var broken []uuid.UUID
	for i := range 40 {
		d := e.AddFile(t, uuid.Nil, fmt.Sprintf("f%02d.txt", i)) // a card only
		e.Reconcile(t, tg, d.NodeID, int64(i+1))
		e.Source.FailFor(d.NodeID, errors.New("pipeline: decode the probe artifact: unexpected end of JSON input"))
		broken = append(broken, d.NodeID)
	}
	later := e.AddFile(t, uuid.Nil, "novo.txt", "texto novo")
	e.Reconcile(t, tg, later.NodeID, 100)

	start := time.Now()
	more, err := b.RunOnce(ctx, tg.ID, time.Minute)
	if err != nil || more {
		t.Errorf("RunOnce = %v, %v; want no work left that it can do", more, err)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Errorf("RunOnce took %v: it must not go round the points it put back until its budget runs out", d)
	}
	for id, r := range e.Rows(t, tg.ID, later.NodeID) {
		if r.DenseHash != r.ContentHash {
			t.Errorf("point %s of a readable file has no vector", id)
		}
	}
	if r := e.Rows(t, tg.ID, broken[0])[index.CardPointID(broken[0])]; r.DenseHash != "" {
		t.Errorf("an unreadable card was marked embedded: %+v", r)
	}

	// Once the file reads again, the next run embeds it.
	e.Source.FailFor(broken[0], nil)
	if _, err := b.RunOnce(ctx, tg.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if r := e.Rows(t, tg.ID, broken[0])[index.CardPointID(broken[0])]; r.DenseHash != r.ContentHash {
		t.Errorf("a card that reads again was not embedded: %+v", r)
	}
}
