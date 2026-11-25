// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/qdrant/go-client/qdrant"
	"google.golang.org/protobuf/types/known/timestamppb"

	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/index/indextest"
	"github.com/syvoray/sfm/server/internal/pipeline"
)

var testModel = index.Model{ID: uuid.MustParse("018f3b5e-7c1a-7000-8000-00000000e001"), Family: "fake-embed", Dimension: 4, FormatVersion: "1"}

func TestReconcileNewFile(t *testing.T) {
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	d := e.AddFile(t, uuid.Nil, "contrato-aluguel.pdf", "reajuste anual do aluguel", "multa por atraso")
	if work := e.Reconcile(t, tg, d.NodeID, 5); !work {
		t.Error("a new file leaves dense work")
	}
	chunks := e.Points(t, tg.ChunksCollection, d.NodeID)
	if len(chunks) != 3 {
		t.Fatalf("chunk points = %d, want card + 2", len(chunks))
	}
	card := chunks[index.CardPointID(d.NodeID)]
	if card["kind"].GetStringValue() != "card" || card["seq"].GetIntegerValue() != 5 || card["trashed"].GetBoolValue() {
		t.Errorf("card payload = %v", card)
	}
	file := e.Points(t, tg.FilesCollection, d.NodeID)[d.NodeID]
	if file["name"].GetStringValue() != "contrato-aluguel.pdf" || file["card_text"].GetStringValue() != index.CardText(d) {
		t.Errorf("file payload = %v", file)
	}
	for id := range chunks {
		if e.HasDense(t, tg.ChunksCollection, index.VectorDense, id) {
			t.Errorf("point %s got a dense vector from the syncer", id)
		}
	}
	rows := e.Rows(t, tg.ID, d.NodeID)
	if len(rows) != 3 {
		t.Fatalf("rows = %d", len(rows))
	}
	for id, r := range rows {
		if r.DenseHash != "" || r.AppliedSeq != 5 || r.ContentHash == "" {
			t.Errorf("row %s = %+v", id, r)
		}
	}
}

func TestReconcileRenameKeepsDenseVectors(t *testing.T) {
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	d := e.AddFile(t, uuid.Nil, "contrato-aluguel.pdf", "reajuste anual do aluguel")
	e.Reconcile(t, tg, d.NodeID, 5)
	e.MarkAllDense(t, tg, d.NodeID)
	before := e.Rows(t, tg.ID, d.NodeID)

	d = e.Source.Get(d.NodeID)
	d.Name = "contrato-2023.pdf"
	e.Source.Put(d)
	if work := e.Reconcile(t, tg, d.NodeID, 6); !work {
		t.Error("a renamed card needs a new dense vector")
	}
	cardID := index.CardPointID(d.NodeID)
	for id, p := range e.Points(t, tg.ChunksCollection, d.NodeID) {
		if p["name"].GetStringValue() != "contrato-2023.pdf" || p["seq"].GetIntegerValue() != 6 {
			t.Errorf("point %s payload = %v", id, p)
		}
	}
	if !e.HasDense(t, tg.ChunksCollection, index.VectorDense, cardID) || !e.HasDense(t, tg.FilesCollection, index.VectorCard, d.NodeID) {
		t.Error("the old card vector must stay until the backfill replaces it")
	}
	after := e.Rows(t, tg.ID, d.NodeID)
	if c := after[cardID]; c.ContentHash == before[cardID].ContentHash || c.DenseHash != before[cardID].DenseHash {
		t.Errorf("card row = %+v; want a new content hash and the old dense hash", c)
	}
	for id, r := range after {
		if id != cardID && (r.DenseHash != r.ContentHash || r.AppliedSeq != 6) {
			t.Errorf("content row %s = %+v; a rename must not touch its vector", id, r)
		}
	}
}

func TestReconcileDropsRemovedChunks(t *testing.T) {
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	d := e.AddFile(t, uuid.Nil, "notas.txt", "primeiro trecho", "segundo trecho")
	e.Reconcile(t, tg, d.NodeID, 1)
	d = e.Source.Get(d.NodeID)
	d.Chunks = d.Chunks[:1]
	e.Source.Put(d)
	e.Reconcile(t, tg, d.NodeID, 2)
	if n, r := len(e.Points(t, tg.ChunksCollection, d.NodeID)), len(e.Rows(t, tg.ID, d.NodeID)); n != 2 || r != 2 {
		t.Errorf("points = %d, rows = %d; want card + 1", n, r)
	}
}

func TestReconcileTrashedFile(t *testing.T) {
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	d := e.AddFile(t, uuid.Nil, "velho.txt", "texto")
	d.TrashedAt = ptr(time.Now())
	e.Source.Put(d)
	e.Reconcile(t, tg, d.NodeID, 3)
	for id, p := range e.Points(t, tg.ChunksCollection, d.NodeID) {
		if !p["trashed"].GetBoolValue() {
			t.Errorf("point %s is not marked trashed", id)
		}
	}
	if f := e.Points(t, tg.FilesCollection, d.NodeID)[d.NodeID]; f["trashed_at"] == nil {
		t.Errorf("file payload without trashed_at: %v", f)
	}
}

func TestReconcileGoneDeletesPointsAndRows(t *testing.T) {
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	folder := e.AddFolder(t, uuid.Nil, "Antigos")
	inside := e.AddFile(t, folder, "a.txt", "um")
	alone := e.AddFile(t, uuid.Nil, "b.txt", "dois")
	for _, n := range []uuid.UUID{inside.NodeID, alone.NodeID} {
		e.Reconcile(t, tg, n, 1)
	}
	e.Source.Remove(alone.NodeID)
	e.Reconcile(t, tg, alone.NodeID, 2)
	e.Source.Remove(inside.NodeID)
	e.Source.Remove(folder)
	e.Reconcile(t, tg, folder, 3) // a purged folder takes the points of what was below it
	for _, n := range []uuid.UUID{inside.NodeID, alone.NodeID} {
		if p, r := e.Points(t, tg.ChunksCollection, n), e.Rows(t, tg.ID, n); len(p) != 0 || len(r) != 0 {
			t.Errorf("node %s: %d points and %d rows left", n, len(p), len(r))
		}
		if p := e.Points(t, tg.FilesCollection, n); len(p) != 0 {
			t.Errorf("node %s: file point left", n)
		}
	}
}

func TestReconcileCopiesDenseFromSameModel(t *testing.T) {
	e := indextest.NewEnv(t)
	active := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	d := e.AddFile(t, uuid.Nil, "contrato.pdf", "reajuste")
	e.Reconcile(t, active, d.NodeID, 1)
	e.MarkAllDense(t, active, d.NodeID)
	building := e.AddTarget(t, indextest.TargetSpec{State: index.StateBuilding, Model: testModel, CopyFrom: active.ID})
	if work := e.Reconcile(t, building, d.NodeID, 1); work {
		t.Error("vectors of identical texts are copied, not recomputed")
	}
	for id, r := range e.Rows(t, building.ID, d.NodeID) {
		if r.DenseHash != r.ContentHash || !e.HasDense(t, building.ChunksCollection, index.VectorDense, id) {
			t.Errorf("point %s was not copied: %+v", id, r)
		}
	}
	if !e.HasDense(t, building.FilesCollection, index.VectorCard, d.NodeID) {
		t.Error("the file point did not get the card vector")
	}
}

func TestReconcileSanitizesInvalidUTF8(t *testing.T) {
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	d := e.AddFile(t, uuid.Nil, "bad\xffname.txt", "texto\xfe quebrado")
	e.Reconcile(t, tg, d.NodeID, 1)
	if f := e.Points(t, tg.FilesCollection, d.NodeID)[d.NodeID]; f["name"].GetStringValue() != "bad�name.txt" {
		t.Errorf("name = %q", f["name"].GetStringValue())
	}
}

// A building target copies only the vectors of texts its source embedded as they are now.
func TestReconcileCopiesOnlyIdenticalTexts(t *testing.T) {
	e := indextest.NewEnv(t)
	active := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	d := e.AddFile(t, uuid.Nil, "contrato.pdf", "reajuste", "multa")
	e.Reconcile(t, active, d.NodeID, 1)
	e.MarkAllDense(t, active, d.NodeID)
	stored := e.Source.Get(d.NodeID)
	stored.Chunks[1].Text = "multa de 2% ao mês" // same point, another text
	e.Source.Put(stored)
	building := e.AddTarget(t, indextest.TargetSpec{State: index.StateBuilding, Model: testModel, CopyFrom: active.ID})
	if work := e.Reconcile(t, building, d.NodeID, 2); !work {
		t.Error("a text the source never embedded needs its own vector")
	}
	changed := stored.Chunks[1].ID
	for id, r := range e.Rows(t, building.ID, d.NodeID) {
		copied := e.HasDense(t, building.ChunksCollection, index.VectorDense, id)
		if id == changed && (copied || r.DenseHash != "") {
			t.Errorf("the changed chunk got the old text's vector: %+v", r)
		}
		if id != changed && (!copied || r.DenseHash != r.ContentHash) {
			t.Errorf("point %s of an unchanged text was not copied: %+v", id, r)
		}
	}
}

// Vectors of another model, or of the same model at another size, are never copied.
func TestReconcileNeverCopiesAcrossModels(t *testing.T) {
	e := indextest.NewEnv(t)
	active := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	d := e.AddFile(t, uuid.Nil, "contrato.pdf", "reajuste")
	e.Reconcile(t, active, d.NodeID, 1)
	e.MarkAllDense(t, active, d.NodeID)
	other := index.Model{ID: uuid.New(), Family: "other-embed", Dimension: 8, FormatVersion: "1"}
	building := e.AddTarget(t, indextest.TargetSpec{State: index.StateBuilding, Model: other, CopyFrom: active.ID})
	if work := e.Reconcile(t, building, d.NodeID, 1); !work {
		t.Error("another model's points need their own vectors")
	}
	for id := range e.Rows(t, building.ID, d.NodeID) {
		if e.HasDense(t, building.ChunksCollection, index.VectorDense, id) {
			t.Errorf("point %s got a vector of another model", id)
		}
	}
}

// A target without a model never has dense work.
func TestReconcileSparseOnlyTarget(t *testing.T) {
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive})
	d := e.AddFile(t, uuid.Nil, "notas.txt", "primeiro trecho")
	if work := e.Reconcile(t, tg, d.NodeID, 1); work {
		t.Error("a sparse-only target has no dense work")
	}
	if n := len(e.Points(t, tg.ChunksCollection, d.NodeID)); n != 2 {
		t.Errorf("chunk points = %d, want card + 1", n)
	}
}

// The file point follows the node too: a rename reaches its payload and its card text.
func TestReconcileUpdatesTheFilePoint(t *testing.T) {
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	d := e.AddFile(t, uuid.Nil, "contrato-aluguel.pdf", "reajuste anual do aluguel")
	e.Reconcile(t, tg, d.NodeID, 5)
	d = e.Source.Get(d.NodeID)
	d.Name = "contrato-2023.pdf"
	e.Source.Put(d)
	e.Reconcile(t, tg, d.NodeID, 6)
	d, _ = e.Source.FileDoc(t.Context(), d.NodeID)
	f := e.Points(t, tg.FilesCollection, d.NodeID)[d.NodeID]
	if f["name"].GetStringValue() != "contrato-2023.pdf" || f["card_text"].GetStringValue() != index.CardText(d) || f["seq"].GetIntegerValue() != 6 {
		t.Errorf("file payload after the rename = %v", f)
	}
}

// Fields that become unknown (a scanned photo replaced by a PDF whose probe and analysis are
// pending) leave every point of the file, so filters stop matching the old version.
func TestReconcileClearsFieldsThatBecameUnknown(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive})
	d := e.AddFile(t, uuid.Nil, "scan.jpg", "the same passage")
	doc := e.Source.Get(d.NodeID)
	taken := time.Date(2019, 7, 1, 10, 0, 0, 0, time.UTC)
	doc.Probe.CapturedAt, doc.Category, doc.MediaKind = &taken, "photo", "image"
	e.Source.Put(doc)
	e.Reconcile(t, tg, d.NodeID, 1)

	doc = e.Source.Get(d.NodeID)
	doc.Name, doc.Category, doc.MediaKind = "scan.pdf", "", ""
	doc.Probe = &pipeline.Probe{Extension: "pdf"}
	e.Source.Put(doc)
	e.Reconcile(t, tg, d.NodeID, 2)

	for _, c := range []*qdrant.Condition{
		qdrant.NewMatch("category", "photo"),
		qdrant.NewMatch("media_kind", "image"),
		qdrant.NewDatetimeRange("captured_at", &qdrant.DatetimeRange{Lte: timestamppb.Now()}),
	} {
		for _, coll := range []string{tg.ChunksCollection, tg.FilesCollection} {
			n, err := e.Qdrant.Count(ctx, &qdrant.CountPoints{CollectionName: coll, Exact: qdrant.PtrOf(true),
				Filter: &qdrant.Filter{Must: []*qdrant.Condition{c, qdrant.NewMatch("node_id", d.NodeID.String())}}})
			if err != nil {
				t.Fatal(err)
			}
			if n != 0 {
				t.Errorf("%d points of %s still match %v", n, coll, c)
			}
		}
	}
}
