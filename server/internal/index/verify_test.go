// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/qdrant/go-client/qdrant"

	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/index/indextest"
	"github.com/syvoray/sfm/server/internal/lexical"
)

func firstFile(t *testing.T, e *indextest.Env) index.FileDoc {
	t.Helper()
	ids, err := e.Source.FileNodesAfter(context.Background(), uuid.Nil, 1)
	if err != nil || len(ids) == 0 {
		t.Fatal("no file", err)
	}
	return e.Source.Get(ids[0])
}

func TestVerifyRestoresMissingPoints(t *testing.T) {
	ctx := context.Background()
	e, _, m, a := filledActive(t)
	d := firstFile(t, e)
	chunk := d.Chunks[0].ID
	if err := e.Writer.Delete(ctx, a.ChunksCollection, []uuid.UUID{chunk}); err != nil {
		t.Fatal(err)
	}
	if err := e.Writer.Delete(ctx, a.FilesCollection, []uuid.UUID{d.NodeID}); err != nil {
		t.Fatal(err)
	}
	if err := m.Verify(ctx, 500); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.Points(t, a.ChunksCollection, d.NodeID)[chunk]; !ok {
		t.Error("the missing chunk point was not written again")
	}
	if len(e.Points(t, a.FilesCollection, d.NodeID)) != 1 {
		t.Error("the missing file point was not written again")
	}
	if r := e.Rows(t, a.ID, d.NodeID)[chunk]; r.DenseHash != "" {
		t.Errorf("a rewritten point waits for its vector: %+v", r)
	}
}

func TestVerifyRefreshesAnOldSeq(t *testing.T) {
	ctx := context.Background()
	e, _, m, a := filledActive(t)
	d := firstFile(t, e)
	if err := e.Writer.SetPayload(ctx, a.ChunksCollection, d.Chunks[0].ID, map[string]any{"seq": int64(-1)}); err != nil {
		t.Fatal(err)
	}
	if err := m.Verify(ctx, 500); err != nil {
		t.Fatal(err)
	}
	want := e.Rows(t, a.ID, d.NodeID)[d.Chunks[0].ID].AppliedSeq
	if got := e.Points(t, a.ChunksCollection, d.NodeID)[d.Chunks[0].ID]["seq"].GetIntegerValue(); got != want {
		t.Errorf("seq = %d, want %d", got, want)
	}
}

func TestVerifyResetsALostDenseVector(t *testing.T) {
	ctx := context.Background()
	e, _, m, a := filledActive(t)
	d := firstFile(t, e)
	if _, err := e.Qdrant.DeleteVectors(ctx, &qdrant.DeletePointVectors{CollectionName: a.ChunksCollection, Wait: ptr(true),
		PointsSelector: qdrant.NewPointsSelector(qdrant.NewID(d.Chunks[0].ID.String())),
		Vectors:        &qdrant.VectorsSelector{Names: []string{index.VectorDense}}}); err != nil {
		t.Fatal(err)
	}
	if err := m.Verify(ctx, 500); err != nil {
		t.Fatal(err)
	}
	if n, _ := e.Store.Queries().CountIndexPoints(ctx, a.ID); n.DenseWork != 1 {
		t.Errorf("dense work = %d, want the point whose vector was lost", n.DenseWork)
	}
}

func TestVerifyDeletesOrphans(t *testing.T) {
	ctx := context.Background()
	e, _, m, a := filledActive(t)
	d := firstFile(t, e)
	stray := uuid.New()
	if err := e.Writer.Upsert(ctx, a.ChunksCollection, index.VectorDense, []index.Point{
		{ID: stray, Lex: lexical.Document("perdido"), Payload: index.ChunkFields(d, 1)},
	}); err != nil {
		t.Fatal(err)
	}
	gone := e.AddFile(t, uuid.Nil, "apagado.txt", "sumiu")
	e.Reconcile(t, a, gone.NodeID, 1)
	e.Source.Remove(gone.NodeID) // purged without a change reaching the index
	if err := m.Verify(ctx, 500); err != nil {
		t.Fatal(err)
	}
	if _, ok := e.Points(t, a.ChunksCollection, d.NodeID)[stray]; ok {
		t.Error("a point no row knows must be deleted")
	}
	if len(e.Points(t, a.ChunksCollection, gone.NodeID)) != 0 || len(e.Rows(t, a.ID, gone.NodeID)) != 0 {
		t.Error("the points of a node that no longer exists must be deleted")
	}
}

func TestVerifyIndexesANeverIndexedFile(t *testing.T) {
	ctx := context.Background()
	e, _, m, a := filledActive(t)
	missed := e.AddFile(t, uuid.Nil, "esquecido.txt", "nunca indexado")
	for i := 0; i < 4; i++ { // one node per page: it takes a few passes, wrapping around
		if err := m.Verify(ctx, 1); err != nil {
			t.Fatal(err)
		}
	}
	if len(e.Rows(t, a.ID, missed.NodeID)) != 2 {
		t.Error("a file that never reached the index must be indexed")
	}
}
