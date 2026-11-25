// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/qdrant/go-client/qdrant"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/fakeai"
	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/index/indextest"
	"github.com/syvoray/sfm/server/internal/store/db"
)

func filledActive(t *testing.T) (*indextest.Env, *swapAI, *index.Manager, index.Target) {
	t.Helper()
	ctx := context.Background()
	e, sa, m := newManager(t)
	a, err := m.EnsureActive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"contrato.pdf", "ferias.jpg"} {
		d := e.AddFile(t, uuid.Nil, name, "texto de "+name)
		e.Changes.Append(e.Space, d.NodeID, changes.NodeCreated)
	}
	if done, err := m.Fill(ctx, a.ID, time.Minute); err != nil || !done {
		t.Fatalf("Fill = %v, %v", done, err)
	}
	if _, err := m.Backfill().RunOnce(ctx, a.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	return e, sa, m, targetByID(t, e, a.ID)
}

func states(t *testing.T, m *index.Manager) map[uuid.UUID]index.State {
	t.Helper()
	ts, err := m.Catalog().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	out := map[uuid.UUID]index.State{}
	for _, tg := range ts {
		out[tg.ID] = tg.State
	}
	return out
}

// A same-model reindex copies the vectors of a long document (300 chunks at 4096 dimensions, more
// than gRPC's default 4 MiB in one answer) instead of failing its fill for good.
func TestFillCopiesTheVectorsOfALargeDocument(t *testing.T) {
	ctx := context.Background()
	e, _, m := newManager(t)
	model := index.Model{ID: uuid.New(), Family: "qwen3-embedding-8b", Dimension: 4096, FormatVersion: "1"}
	a := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: model})
	texts := make([]string, 300)
	for i := range texts {
		texts[i] = fmt.Sprintf("página %d do manual de manutenção da caldeira", i)
	}
	book := e.AddFile(t, uuid.Nil, "manual.pdf", texts...)
	e.Reconcile(t, a, book.NodeID, 1)
	e.MarkAllDense(t, a, book.NodeID)
	b := e.AddTarget(t, indextest.TargetSpec{State: index.StateBuilding, Model: model, CopyFrom: a.ID})
	if done, err := m.Fill(ctx, b.ID, time.Minute); err != nil || !done {
		t.Fatalf("Fill = %v, %v", done, err)
	}
	rows := e.Rows(t, b.ID, book.NodeID)
	if len(rows) != 301 {
		t.Fatalf("%d rows, want 301", len(rows))
	}
	for id, r := range rows {
		if r.DenseHash != r.ContentHash {
			t.Fatalf("point %s was not copied: %+v", id, r)
		}
	}
	if !e.HasDense(t, b.ChunksCollection, index.VectorDense, book.Chunks[299].ID) {
		t.Error("the last chunk has no vector")
	}
}

func TestReindexWithTheSameModelCopiesAndSwaps(t *testing.T) {
	ctx := context.Background()
	e, sa, m, a := filledActive(t)
	b, err := m.StartReindex(ctx, index.ReindexOptions{})
	if err != nil || b.State != index.StateBuilding || b.CopyFromID != a.ID || b.Quantization != a.Quantization {
		t.Fatalf("StartReindex = %+v, %v", b, err)
	}
	if done, err := m.Fill(ctx, b.ID, time.Minute); err != nil || !done {
		t.Fatal(done, err)
	}
	before := sa.embedded()
	if _, err := m.Backfill().RunOnce(ctx, b.ID, time.Minute); err != nil || sa.embedded() != before {
		t.Errorf("same model: %d texts re-embedded, want 0 (%v)", sa.embedded()-before, err)
	}
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if got := states(t, m); len(got) != 1 || got[b.ID] != index.StateActive {
		t.Errorf("targets after the swap = %v; want only the new one, active", got)
	}
	files, _ := index.Aliases(e.Prefix)
	aliases, _ := e.Qdrant.ListAliases(ctx)
	for _, al := range aliases {
		if al.GetAliasName() == files && al.GetCollectionName() != b.FilesCollection {
			t.Errorf("alias %s -> %s", files, al.GetCollectionName())
		}
	}
	if ok, _ := e.Qdrant.CollectionExists(ctx, a.ChunksCollection); ok {
		t.Error("the retired target's collections must be deleted")
	}
}

func TestSwapWaitsForFillCursorAndDenseWork(t *testing.T) {
	ctx := context.Background()
	e, sa, m, a := filledActive(t)
	other := ai.EmbedModel{ID: uuid.New(), Family: "other-embed", Dimension: a.Model.Dimension, FormatVersion: "1"}
	sa.set(func(s *swapAI) { s.model = &other })
	b, err := m.StartReindex(ctx, index.ReindexOptions{})
	if err != nil || b.CopyFromID != uuid.Nil {
		t.Fatalf("StartReindex = %+v, %v", b, err)
	}
	q := e.Store.Queries()
	stillBuilding := func(step string) {
		t.Helper()
		if err := m.Maintain(ctx); err != nil {
			t.Fatal(err)
		}
		if states(t, m)[b.ID] != index.StateBuilding {
			t.Fatalf("%s: swapped too early", step)
		}
	}
	stillBuilding("not filled")
	if _, err := m.Fill(ctx, b.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	stillBuilding("dense work left")
	if _, err := m.Backfill().RunOnce(ctx, b.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := q.AdvanceIndexTargetCursor(ctx, db.AdvanceIndexTargetCursorParams{ID: a.ID, CursorSeq: 100}); err != nil {
		t.Fatal(err)
	}
	stillBuilding("cursor behind")
	if err := q.AdvanceIndexTargetCursor(ctx, db.AdvanceIndexTargetCursorParams{ID: b.ID, CursorSeq: 100}); err != nil {
		t.Fatal(err)
	}
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if states(t, m)[b.ID] != index.StateActive {
		t.Error("all three conditions hold: the aliases must switch")
	}
}

func TestModelChangeStartsAReindexAndDefersTheActiveTarget(t *testing.T) {
	ctx := context.Background()
	e, sa, m, a := filledActive(t)
	other := ai.EmbedModel{ID: uuid.New(), Family: "other-embed", Dimension: 32, FormatVersion: "1"}
	sa.set(func(s *swapAI) { s.model = &other })
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	ts, _ := m.Catalog().List(ctx)
	if len(ts) != 2 || ts[1].State != index.StateBuilding || ts[1].Fingerprint != index.Fingerprint(index.ModelOf(other)) {
		t.Fatalf("targets = %+v; a new model must start a reindex", ts)
	}
	if !index.DenseDeferred(ts[0], ts) {
		t.Error("the active target must not pay for vectors of the old model meanwhile")
	}
	d := e.AddFile(t, uuid.Nil, "novo.txt", "conteúdo novo")
	e.Changes.Append(e.Space, d.NodeID, changes.NodeCreated)
	if _, err := m.Syncer().SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}
	before := sa.embedded()
	if _, err := m.Backfill().RunOnce(ctx, a.ID, time.Minute); err != nil || sa.embedded() != before {
		t.Errorf("the deferred active target embedded %d texts (%v)", sa.embedded()-before, err)
	}
}

func TestFirstEmbeddingModelIsAReindex(t *testing.T) {
	ctx := context.Background()
	e, sa, m := newManager(t)
	sa.set(func(s *swapAI) { s.noModel = true })
	a, _ := m.EnsureActive(ctx)
	e.AddFile(t, uuid.Nil, "a.txt", "um")
	if _, err := m.Fill(ctx, a.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := m.Maintain(ctx); err != nil || len(states(t, m)) != 1 {
		t.Fatalf("without a model nothing changes: %v %v", states(t, m), err)
	}
	sa.set(func(s *swapAI) { s.noModel = false })
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	ts, _ := m.Catalog().List(ctx)
	b := ts[len(ts)-1]
	if b.State != index.StateBuilding || !b.HasModel() {
		t.Fatalf("configuring the first model must start a reindex: %+v", ts)
	}
	if _, err := m.Fill(ctx, b.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := m.Backfill().RunOnce(ctx, b.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if got := states(t, m); len(got) != 1 || got[b.ID] != index.StateActive {
		t.Errorf("targets = %v", got)
	}
}

func TestNoModelKeepsTheActiveTarget(t *testing.T) {
	ctx := context.Background()
	_, sa, m, a := filledActive(t)
	sa.set(func(s *swapAI) { s.noModel = true })
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if got := states(t, m); len(got) != 1 || got[a.ID] != index.StateActive {
		t.Errorf("unbinding the embed role must not throw the dense vectors away: %v", got)
	}
}

func TestReindexRequestAndConflict(t *testing.T) {
	ctx := context.Background()
	e, _, m, _ := filledActive(t)
	if err := index.RequestReindex(ctx, e.Store.Queries(), index.ReindexOptions{Quantization: "binary"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	ts, _ := m.Catalog().List(ctx)
	if len(ts) != 2 || ts[1].State != index.StateBuilding || ts[1].Quantization != "binary" {
		t.Fatalf("targets = %+v", ts)
	}
	var ae *apperr.Error
	if err := m.RequestReindex(ctx, index.ReindexOptions{}); !errors.As(err, &ae) || ae.Kind != apperr.Conflict || ae.Code != "reindex_running" {
		t.Errorf("RequestReindex while building = %v", err)
	}
	if _, err := m.StartReindex(ctx, index.ReindexOptions{}); !errors.As(err, &ae) || ae.Code != "reindex_running" {
		t.Errorf("StartReindex while building = %v", err)
	}
	if err := index.RequestReindex(ctx, e.Store.Queries(), index.ReindexOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := m.Maintain(ctx); err != nil || len(states(t, m)) != 2 {
		t.Errorf("a request while a reindex runs is satisfied by it: %v, %v", states(t, m), err)
	}
}

func TestRestoreIntoAnEmptyQdrantRebuildsAtOnce(t *testing.T) {
	ctx := context.Background()
	e, _, m, a := filledActive(t)
	for _, coll := range []string{a.FilesCollection, a.ChunksCollection} { // Postgres restored, Qdrant empty
		if err := e.Qdrant.DeleteCollection(ctx, coll); err != nil {
			t.Fatal(err)
		}
	}
	if st, err := m.Status(ctx); err != nil || st.ReindexRequired != "collections_missing" {
		t.Errorf("status before the repair = %+v, %v", st, err)
	}
	if err := index.RequestReindex(ctx, e.Store.Queries(), index.ReindexOptions{}); err != nil { // sfm admin reindex
		t.Fatal(err)
	}
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	ts, _ := m.Catalog().List(ctx)
	if len(ts) != 1 || ts[0].ID == a.ID || ts[0].State != index.StateActive || ts[0].Filled || ts[0].CopyFromID != uuid.Nil {
		t.Fatalf("targets = %+v; want one new active target, not yet filled", ts)
	}
	c := ts[0]
	files, chunks := index.Aliases(e.Prefix)
	aliases, _ := e.Qdrant.ListAliases(ctx)
	got := map[string]string{}
	for _, al := range aliases {
		got[al.GetAliasName()] = al.GetCollectionName()
	}
	if got[files] != c.FilesCollection || got[chunks] != c.ChunksCollection {
		t.Errorf("aliases = %v", got)
	}
	if err := m.Maintain(ctx); err != nil || len(states(t, m)) != 1 {
		t.Errorf("the request was satisfied by the rebuild; no second target: %v, %v", states(t, m), err)
	}
	if done, err := m.Fill(ctx, c.ID, time.Minute); err != nil || !done {
		t.Fatal(done, err)
	}
	if _, err := m.Backfill().RunOnce(ctx, c.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if st, _ := m.Status(ctx); st.State != "ready" || st.Coverage != 1 || st.ReindexRequired != "" {
		t.Errorf("after the rebuild: %+v", st)
	}
}

func TestMaintainWithQdrantDownChangesNothing(t *testing.T) {
	ctx := context.Background()
	e, sa, m, a := filledActive(t)
	dead, err := qdrant.NewClient(&qdrant.Config{Host: "127.0.0.1", Port: 1, SkipCompatibilityCheck: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dead.Close() }()
	down := index.NewManager(index.Deps{Store: e.Store, Qdrant: dead, AI: sa, Source: e.Source, Changes: e.Changes,
		Events: &recorder{}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, index.Config{Prefix: e.Prefix})
	if err := down.Maintain(ctx); err == nil {
		t.Error("Maintain must report that Qdrant is unreachable")
	}
	if got := states(t, m); len(got) != 1 || got[a.ID] != index.StateActive {
		t.Errorf("an unreachable Qdrant is not a lost index: %v", got)
	}
}

func TestStatusAndEstimate(t *testing.T) {
	ctx := context.Background()
	e, sa, m := newManager(t)
	a, _ := m.EnsureActive(ctx)
	var tokens int64
	for _, name := range []string{"a.txt", "b.txt"} {
		d := e.AddFile(t, uuid.Nil, name, "texto de "+name)
		tokens += int64(index.EstimateTokens(index.CardText(d)) + index.EstimateTokens(index.ChunkText(d.Chunks[0])))
	}
	if _, err := m.Fill(ctx, a.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	st, err := m.Status(ctx)
	if err != nil || st.State != "backfilling" || st.Coverage != 0 || st.ReindexRequired != "" {
		t.Errorf("before the backfill: %+v, %v", st, err)
	}
	if st.Estimate != (index.Estimate{Points: 4, Tokens: tokens, Calls: 1}) {
		t.Errorf("estimate = %+v, want 4 points, %d tokens, 1 call", st.Estimate, tokens)
	}
	if _, err := m.Backfill().RunOnce(ctx, a.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if st, _ = m.Status(ctx); st.State != "ready" || st.Coverage != 1 || len(st.Targets) != 1 {
		t.Errorf("after the backfill: %+v", st)
	}
	other := ai.EmbedModel{ID: uuid.New(), Family: "other-embed", Dimension: 32, FormatVersion: "1"}
	sa.set(func(s *swapAI) { s.model = &other })
	if st, _ = m.Status(ctx); st.ReindexRequired != "embed_model_changed" {
		t.Errorf("a new model not yet reindexed: %+v", st)
	}
}

func TestMaintainPublishesProgress(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	svc, _ := fakeai.NewService(t, e.Store)
	rec := &recorder{}
	m := index.NewManager(index.Deps{Store: e.Store, Qdrant: e.Qdrant, AI: &swapAI{AI: svc}, Source: e.Source,
		Changes: e.Changes, Events: rec, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}, index.Config{Prefix: e.Prefix})
	a, _ := m.EnsureActive(ctx)
	e.AddFile(t, uuid.Nil, "a.txt", "um")
	if _, err := m.Fill(ctx, a.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	rec.mu.Lock()
	defer rec.mu.Unlock()
	if len(rec.events) == 0 {
		t.Fatal("no index.progress event")
	}
	ev := rec.events[len(rec.events)-1]
	data, _ := ev.Data.(map[string]any)
	if ev.Type != "index.progress" || ev.UserID != nil || ev.SpaceID != nil || data["state"] != "backfilling" ||
		data["done"] != int64(0) || data["total"] != int64(2) {
		t.Errorf("event = %+v", ev)
	}
}

func TestEmbedRoleChangeTriggersCanaryCheck(t *testing.T) {
	ctx := context.Background()
	_, sa, m := newManager(t)
	if err := m.Start(ctx, &fakeQueue{}); err != nil {
		t.Fatal(err)
	}
	impostor, _ := sa.EmbedModel(ctx)
	impostor.ID = uuid.New()
	sa.set(func(s *swapAI) { s.model, s.negate = &impostor, true })
	sa.subs[0](ai.RoleStatus{Role: ai.RoleEmbed, Bound: true, Available: true, Provider: "elsewhere", Model: "same-name"})
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	ts, _ := m.Catalog().List(ctx)
	if !ts[0].DenseBlocked {
		t.Error("a change in the embed role must run the canary check at the next maintenance tick")
	}
}

// A lost active target is replaced by the next maintenance tick, without any request: by the
// building target when it still has its collections, by a new target otherwise.
func TestMaintainReplacesALostActiveTarget(t *testing.T) {
	ctx := context.Background()
	e, _, m, a := filledActive(t)
	b, err := m.StartReindex(ctx, index.ReindexOptions{})
	if err != nil {
		t.Fatal(err)
	}
	for _, coll := range []string{a.FilesCollection, a.ChunksCollection} {
		if err := e.Qdrant.DeleteCollection(ctx, coll); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if got := states(t, m); len(got) != 1 || got[b.ID] != index.StateActive {
		t.Fatalf("targets = %v; the building target must take the lost one's place", got)
	}
	for _, coll := range []string{b.FilesCollection, b.ChunksCollection} {
		if err := e.Qdrant.DeleteCollection(ctx, coll); err != nil {
			t.Fatal(err)
		}
	}
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	ts, _ := m.Catalog().List(ctx)
	if len(ts) != 1 || ts[0].ID == b.ID || ts[0].State != index.StateActive || ts[0].Filled {
		t.Errorf("targets = %+v; a new target must replace the lost one at once", ts)
	}
}

// A building target that lost its collections is abandoned; the active one stays.
func TestMaintainAbandonsALostBuildingTarget(t *testing.T) {
	ctx := context.Background()
	e, _, m, a := filledActive(t)
	b, err := m.StartReindex(ctx, index.ReindexOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Qdrant.DeleteCollection(ctx, b.ChunksCollection); err != nil {
		t.Fatal(err)
	}
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if got := states(t, m); len(got) != 1 || got[a.ID] != index.StateActive {
		t.Errorf("targets = %v; want the active target alone", got)
	}
}

// A blocked active target (another model behind the same name) never lends its vectors.
func TestReindexNeverCopiesFromABlockedTarget(t *testing.T) {
	ctx := context.Background()
	e, _, m, a := filledActive(t)
	if err := e.Store.Queries().SetIndexTargetModelCheck(ctx, db.SetIndexTargetModelCheckParams{
		ID: a.ID, EmbedModelID: a.Model.ID, DenseBlocked: true}); err != nil {
		t.Fatal(err)
	}
	b, err := m.StartReindex(ctx, index.ReindexOptions{})
	if err != nil || b.CopyFromID != uuid.Nil {
		t.Errorf("StartReindex = %+v, %v; want no copy from a blocked target", b, err)
	}
}

func buildingOf(t *testing.T, m *index.Manager) index.Target {
	t.Helper()
	ts, err := m.Catalog().List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, tg := range ts {
		if tg.State == index.StateBuilding {
			return tg
		}
	}
	t.Fatal("no target is being built")
	return index.Target{}
}

// A building target whose canary stops matching (other weights behind the model's name) is
// blocked and can never finish: the status names the problem, and the admin's reindex replaces
// it instead of answering reindex_running.
func TestReindexReplacesABlockedBuildingTarget(t *testing.T) {
	ctx := context.Background()
	e, sa, m, a := filledActive(t)
	other := ai.EmbedModel{ID: uuid.New(), Family: "other-embed", Dimension: a.Model.Dimension, FormatVersion: "1"}
	sa.set(func(s *swapAI) { s.model = &other })
	if err := m.Maintain(ctx); err != nil { // the rebuild for the new model starts
		t.Fatal(err)
	}
	b := buildingOf(t, m)
	if _, err := m.Fill(ctx, b.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	sa.set(func(s *swapAI) { s.negate = true })
	if err := m.CheckCanary(ctx); err != nil {
		t.Fatal(err)
	}
	if !targetByID(t, e, b.ID).DenseBlocked {
		t.Fatal("the building target must be blocked")
	}
	if st, err := m.Status(ctx); err != nil || st.ReindexRequired != "canary_mismatch" {
		t.Errorf("Status.ReindexRequired = %q, %v; want canary_mismatch", st.ReindexRequired, err)
	}

	if err := m.RequestReindex(ctx, index.ReindexOptions{}); err != nil {
		t.Fatalf("RequestReindex: %v; a blocked rebuild must not hold the reindex back", err)
	}
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok := states(t, m)[b.ID]; ok {
		t.Errorf("the blocked target is still there: %v", states(t, m))
	}
	nb := buildingOf(t, m)
	if nb.DenseBlocked || nb.Fingerprint != b.Fingerprint {
		t.Fatalf("the new building target = %+v", nb)
	}
	if done, err := m.Fill(ctx, nb.ID, time.Minute); err != nil || !done {
		t.Fatal(done, err)
	}
	if _, err := m.Backfill().RunOnce(ctx, nb.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if got := states(t, m); got[nb.ID] != index.StateActive {
		t.Errorf("after the rebuild: %v; want the new target active", got)
	}
}

// A rebuild whose only dense work left is rows that cannot be embedded now still swaps: those
// rows wait for their file, not the whole index.
func TestReindexSwapsWithRowsItCannotEmbed(t *testing.T) {
	ctx := context.Background()
	e, sa, m, a := filledActive(t)
	broken := e.AddFile(t, uuid.Nil, "quebrado.txt", "texto")
	other := ai.EmbedModel{ID: uuid.New(), Family: "other-embed", Dimension: a.Model.Dimension, FormatVersion: "1"}
	sa.set(func(s *swapAI) { s.model = &other })
	if err := m.Maintain(ctx); err != nil { // the rebuild for the new model starts
		t.Fatal(err)
	}
	b := buildingOf(t, m)
	if done, err := m.Fill(ctx, b.ID, time.Minute); err != nil || !done {
		t.Fatal(done, err)
	}
	e.Source.FailFor(broken.NodeID, errors.New("pipeline: decode the probe artifact"))
	if _, err := m.Backfill().RunOnce(ctx, b.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if got := states(t, m); got[b.ID] != index.StateActive {
		t.Fatalf("states = %v; the rebuild must swap", got)
	}
	if st, err := m.Status(ctx); err != nil || st.State != "ready" {
		t.Errorf("Status.State = %q, %v; want ready", st.State, err)
	}
}

// Counting a target's points reads all of its rows: an idle target is not counted again on every
// maintenance tick.
func TestMaintainLeavesTheCountsOfAnIdleTargetAlone(t *testing.T) {
	ctx := context.Background()
	e, _, m, a := filledActive(t)
	counted := func() time.Time {
		t.Helper()
		var at time.Time
		if err := e.Store.Pool().QueryRow(ctx, `SELECT updated_at FROM index_targets WHERE id = $1`, a.ID).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	before := counted()
	for range 3 {
		if err := m.Maintain(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if !counted().Equal(before) {
		t.Error("an idle target was counted again")
	}

	// New work is counted at the next tick.
	d := e.AddFile(t, uuid.Nil, "novo.txt", "texto novo")
	e.Reconcile(t, a, d.NodeID, 1)
	if err := m.Maintain(ctx); err != nil {
		t.Fatal(err)
	}
	if got := targetByID(t, e, a.ID); got.PointsTotal != got.PointsDense+2 {
		t.Errorf("counts = %d total, %d dense; want the 2 new points counted", got.PointsTotal, got.PointsDense)
	}
}

// The vectors of a source target that the canary check blocked were made by a model the index no
// longer trusts: a rebuild does not copy them.
func TestFillCopiesNothingFromABlockedTarget(t *testing.T) {
	ctx := context.Background()
	e, _, m := newManager(t)
	a := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	d := e.AddFile(t, uuid.Nil, "a.txt", "texto")
	e.Reconcile(t, a, d.NodeID, 1)
	e.MarkAllDense(t, a, d.NodeID)
	b := e.AddTarget(t, indextest.TargetSpec{State: index.StateBuilding, Model: testModel, CopyFrom: a.ID})
	if err := e.Store.Queries().SetIndexTargetModelCheck(ctx, db.SetIndexTargetModelCheckParams{
		EmbedModelID: a.Model.ID, DenseBlocked: true, ID: a.ID,
	}); err != nil {
		t.Fatal(err)
	}
	if done, err := m.Fill(ctx, b.ID, time.Minute); err != nil || !done {
		t.Fatal(done, err)
	}
	rows := e.Rows(t, b.ID, d.NodeID)
	if len(rows) != 2 {
		t.Fatalf("%d rows, want the card and the chunk", len(rows))
	}
	for id, r := range rows {
		if r.DenseHash != "" {
			t.Errorf("point %s got a vector copied from a blocked target", id)
		}
	}
}
