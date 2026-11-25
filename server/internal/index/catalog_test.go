// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

func migratedStore(t *testing.T) *store.Store {
	t.Helper()
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)
	if _, err := store.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return st
}

func targetParams(gen int64, state string, model uuid.UUID) db.InsertIndexTargetParams {
	return db.InsertIndexTargetParams{
		ID: uuid.Must(uuid.NewV7()), Generation: gen, State: state, Fingerprint: "fp",
		SchemaVersion: 1, TokenizerVersion: 1, EmbedModelID: model, EmbedFamily: "fam",
		EmbedDimension: 64, EmbedFormatVersion: "v1", Quantization: "scalar",
		FilesCollection: fmt.Sprintf("f_%d", gen), ChunksCollection: fmt.Sprintf("c_%d", gen), Canary: []byte(`[]`),
	}
}

func addTarget(t *testing.T, q *db.Queries, state string, model uuid.UUID) uuid.UUID {
	t.Helper()
	gen, err := q.NextIndexTargetGeneration(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	p := targetParams(gen, state, model)
	if err := q.InsertIndexTarget(context.Background(), p); err != nil {
		t.Fatal(err)
	}
	return p.ID
}

func TestAtMostOneActiveAndOneBuildingTarget(t *testing.T) {
	ctx := context.Background()
	q := migratedStore(t).Queries()
	addTarget(t, q, "active", uuid.Nil)
	addTarget(t, q, "building", uuid.Nil)
	addTarget(t, q, "retiring", uuid.Nil)
	addTarget(t, q, "retiring", uuid.Nil)
	for _, state := range []string{"active", "building"} {
		gen, _ := q.NextIndexTargetGeneration(ctx)
		err := q.InsertIndexTarget(ctx, targetParams(gen, state, uuid.Nil))
		var pe *pgconn.PgError
		if !errors.As(err, &pe) || pe.Code != "23505" {
			t.Errorf("second %s target: err = %v, want unique violation 23505", state, err)
		}
	}
}

func TestDenseWorkFollowsHashes(t *testing.T) {
	ctx := context.Background()
	q := migratedStore(t).Queries()
	target := addTarget(t, q, "active", uuid.New())
	node := uuid.New()
	a, b, c := uuid.New(), uuid.New(), uuid.New()
	if err := q.InsertIndexPoints(ctx, db.InsertIndexPointsParams{
		TargetID: target, NodeID: node, Priority: 50, AppliedSeq: 7,
		PointIds: []uuid.UUID{a, b, c}, Kinds: []string{"card", "content", "content"},
		ContentHashes: []string{"ha", "hb", "hc"}, DenseHashes: []string{"", "hb", ""}, Tokens: []int32{10, 20, 30},
	}); err != nil {
		t.Fatal(err)
	}
	if err := q.UpdateIndexPointContent(ctx, db.UpdateIndexPointContentParams{
		TargetID: target, PointID: c, ContentHash: "hc", TokensEst: 30, Priority: 10, AppliedSeq: 7,
	}); err != nil {
		t.Fatal(err)
	}
	work, err := q.ListDenseWork(ctx, db.ListDenseWorkParams{TargetID: target, MaxRows: 10})
	if err != nil || len(work) != 2 || work[0].PointID != a || work[1].PointID != c {
		t.Fatalf("work = %+v, %v; want a (priority 50) then c (priority 10)", work, err)
	}
	n, _ := q.CountIndexPoints(ctx, target)
	if n.Total != 3 || n.Dense != 1 || n.DenseWork != 2 || n.Cards != 1 || n.Tokens != 60 {
		t.Errorf("counts = %+v", n)
	}

	// The text of a changes while its vector is being computed: only c gets marked.
	if err := q.UpdateIndexPointContent(ctx, db.UpdateIndexPointContentParams{
		TargetID: target, PointID: a, ContentHash: "ha2", TokensEst: 10, Priority: 50, AppliedSeq: 8,
	}); err != nil {
		t.Fatal(err)
	}
	done, err := q.MarkDenseDone(ctx, db.MarkDenseDoneParams{
		TargetID: target, PointIds: []uuid.UUID{a, c}, ContentHashes: []string{"ha", "hc"},
	})
	if err != nil || len(done) != 1 || done[0] != c {
		t.Errorf("MarkDenseDone = %v, %v; want only c", done, err)
	}
	stats, err := q.RefreshIndexTargetStats(ctx, target)
	if err != nil || stats.PointsTotal != 3 || stats.PointsDense != 2 {
		t.Errorf("stats = %+v, %v", stats, err)
	}
}

func TestCatalogListAndView(t *testing.T) {
	ctx := context.Background()
	q := migratedStore(t).Queries()
	clock := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	cat := index.NewCatalog(q, "sfm", func() time.Time { return clock })

	v, err := cat.View(ctx, false)
	if err != nil || v.Ready || v.FilesAlias != "sfm_files" || v.ChunksAlias != "sfm_chunks" {
		t.Fatalf("empty view = %+v, %v", v, err)
	}
	model := uuid.New()
	active := addTarget(t, q, "active", model)
	if err := q.InsertIndexPoints(ctx, db.InsertIndexPointsParams{
		TargetID: active, NodeID: uuid.New(), Priority: 50, AppliedSeq: 1,
		PointIds: []uuid.UUID{uuid.New(), uuid.New(), uuid.New(), uuid.New()},
		Kinds:    []string{"card", "content", "content", "content"}, ContentHashes: []string{"1", "2", "3", "4"},
		DenseHashes: []string{"1", "2", "3", ""}, Tokens: []int32{1, 1, 1, 1},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := q.RefreshIndexTargetStats(ctx, active); err != nil {
		t.Fatal(err)
	}
	if v, _ = cat.View(ctx, false); v.Ready {
		t.Errorf("a view younger than 2s must come from the cache: %+v", v)
	}
	clock = clock.Add(3 * time.Second)
	v, _ = cat.View(ctx, false)
	if !v.Ready || v.Model.ID != model || v.Model.Dimension != 64 || !v.Quantized || v.Coverage != 0.75 || v.Reindexing {
		t.Errorf("view = %+v", v)
	}
	addTarget(t, q, "building", uuid.New())
	if v, _ = cat.View(ctx, true); !v.Reindexing {
		t.Errorf("a building target must show as reindexing: %+v", v)
	}

	ts, err := cat.List(ctx)
	if err != nil || len(ts) != 2 || ts[0].ID != active || ts[0].State != index.StateActive || ts[1].State != index.StateBuilding {
		t.Fatalf("List = %+v, %v", ts, err)
	}
	if ts[0].Filled || ts[0].CopyFromID != uuid.Nil || ts[0].Coverage() != 0.75 || !ts[0].HasModel() {
		t.Errorf("active target = %+v", ts[0])
	}
	if c := (index.Target{PointsTotal: 4}).Coverage(); c != 0 {
		t.Errorf("sparse-only coverage = %v, want 0", c)
	}
	if c := (index.Target{Model: index.Model{ID: model}}).Coverage(); c != 1 {
		t.Errorf("empty target coverage = %v, want 1", c)
	}
}
