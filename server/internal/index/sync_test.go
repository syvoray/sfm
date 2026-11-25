// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/qdrant/go-client/qdrant"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/index/indextest"
	"github.com/syvoray/sfm/server/internal/store/db"
)

func cursorOf(t *testing.T, e *indextest.Env, id uuid.UUID) int64 {
	t.Helper()
	ts, err := e.Catalog.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, tg := range ts {
		if tg.ID == id {
			return tg.CursorSeq
		}
	}
	t.Fatalf("target %s not found", id)
	return 0
}

func TestSyncOnceAppliesInOrderAndAdvancesCursor(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	a := e.AddFile(t, uuid.Nil, "a.txt", "primeiro")
	b := e.AddFile(t, uuid.Nil, "b.txt", "segundo")
	e.Changes.Append(e.Space, a.NodeID, changes.NodeCreated)
	e.Changes.Append(e.Space, b.NodeID, changes.NodeCreated)
	d := e.Source.Get(a.NodeID)
	d.Name = "a-renomeado.txt"
	e.Source.Put(d)
	last := e.Changes.Append(e.Space, a.NodeID, changes.NodeUpdated)

	applied, err := e.Syncer.SyncOnce(ctx, 500)
	if err != nil || applied != 3 {
		t.Fatalf("SyncOnce = %d, %v", applied, err)
	}
	if c := cursorOf(t, e, tg.ID); c != last {
		t.Errorf("cursor = %d, want %d", c, last)
	}
	if f := e.Points(t, tg.FilesCollection, a.NodeID)[a.NodeID]; f["name"].GetStringValue() != "a-renomeado.txt" || f["seq"].GetIntegerValue() != last {
		t.Errorf("a = %v", f)
	}
	if len(e.Points(t, tg.ChunksCollection, b.NodeID)) != 2 {
		t.Error("b was not indexed")
	}
	if applied, err := e.Syncer.SyncOnce(ctx, 500); err != nil || applied != 0 {
		t.Errorf("second SyncOnce = %d, %v; want nothing left", applied, err)
	}
}

func TestSyncOnceFeedsEveryLiveTargetFromItsOwnCursor(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	a := e.AddFile(t, uuid.Nil, "a.txt", "um")
	first := e.Changes.Append(e.Space, a.NodeID, changes.NodeCreated)
	active := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	building := e.AddTarget(t, indextest.TargetSpec{State: index.StateBuilding, Model: testModel, Cursor: first})
	retiring := e.AddTarget(t, indextest.TargetSpec{State: index.StateRetiring, Model: testModel})
	b := e.AddFile(t, uuid.Nil, "b.txt", "dois")
	second := e.Changes.Append(e.Space, b.NodeID, changes.NodeCreated)

	if _, err := e.Syncer.SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}
	if len(e.Points(t, active.ChunksCollection, a.NodeID)) == 0 || len(e.Points(t, active.ChunksCollection, b.NodeID)) == 0 {
		t.Error("the active target must get both changes")
	}
	if len(e.Points(t, building.ChunksCollection, a.NodeID)) != 0 || len(e.Points(t, building.ChunksCollection, b.NodeID)) == 0 {
		t.Error("the building target starts after its own cursor")
	}
	if cursorOf(t, e, active.ID) != second || cursorOf(t, e, building.ID) != second {
		t.Error("both live cursors must reach the head")
	}
	if cursorOf(t, e, retiring.ID) != 0 || len(e.Points(t, retiring.ChunksCollection, b.NodeID)) != 0 {
		t.Error("a retiring target is never written")
	}
}

func TestFolderMoveUpdatesDescendantsAtOnce(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	docs := e.AddFolder(t, uuid.Nil, "Documentos")
	archive := e.AddFolder(t, uuid.Nil, "Arquivo")
	year := e.AddFolder(t, docs, "2023")
	f1 := e.AddFile(t, docs, "f1.txt", "um")
	f2 := e.AddFile(t, year, "f2.txt", "dois")
	for _, n := range []uuid.UUID{f1.NodeID, f2.NodeID} {
		e.Changes.Append(e.Space, n, changes.NodeCreated)
	}
	if _, err := e.Syncer.SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}

	moved := e.Source.Get(docs)
	moved.ParentID = archive
	e.Source.Put(moved)
	e.Changes.Append(e.Space, docs, changes.NodeMoved)
	if _, err := e.Syncer.SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}
	want := map[uuid.UUID]struct {
		path      string
		ancestors []string
	}{
		f1.NodeID: {"/Arquivo/Documentos/f1.txt", []string{e.Root.String(), archive.String(), docs.String()}},
		f2.NodeID: {"/Arquivo/Documentos/2023/f2.txt", []string{e.Root.String(), archive.String(), docs.String(), year.String()}},
	}
	for node, w := range want {
		for _, coll := range []string{tg.FilesCollection, tg.ChunksCollection} {
			for id, p := range e.Points(t, coll, node) {
				var anc []string
				for _, v := range p["ancestors"].GetListValue().GetValues() {
					anc = append(anc, v.GetStringValue())
				}
				if p["path"].GetStringValue() != w.path || !slices.Equal(anc, w.ancestors) || p["trashed"].GetBoolValue() {
					t.Errorf("%s point %s: path %q, ancestors %v, trashed %v", coll, id, p["path"].GetStringValue(), anc, p["trashed"].GetBoolValue())
				}
			}
		}
	}
	stale, _ := e.Store.Queries().ListStaleCards(ctx, db.ListStaleCardsParams{TargetID: tg.ID, MaxRows: 10})
	if len(stale) != 2 {
		t.Errorf("stale cards = %v; both cards must be rebuilt later, at low priority", stale)
	}
}

func TestTrashArrivesNodeByNode(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	docs := e.AddFolder(t, uuid.Nil, "Documentos")
	f1 := e.AddFile(t, docs, "f1.txt", "um")
	f2 := e.AddFile(t, docs, "f2.txt", "dois")
	for _, n := range []uuid.UUID{f1.NodeID, f2.NodeID} {
		e.Changes.Append(e.Space, n, changes.NodeCreated)
	}
	if _, err := e.Syncer.SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}
	folder := e.Source.Get(docs)
	folder.TrashedAt = ptr(time.Now())
	e.Source.Put(folder)
	for _, n := range []uuid.UUID{docs, f1.NodeID, f2.NodeID} { // what changes.AppendMany writes for a trashed folder
		e.Changes.Append(e.Space, n, changes.NodeTrashed)
	}
	if _, err := e.Syncer.SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}
	for _, n := range []uuid.UUID{f1.NodeID, f2.NodeID} {
		for id, p := range e.Points(t, tg.ChunksCollection, n) {
			if !p["trashed"].GetBoolValue() {
				t.Errorf("point %s of %s is not trashed", id, n)
			}
		}
	}
	if stale, _ := e.Store.Queries().ListStaleCards(ctx, db.ListStaleCardsParams{TargetID: tg.ID, MaxRows: 10}); len(stale) != 0 {
		t.Errorf("trash changes no card: %v", stale)
	}
}

func TestSyncKeepsCursorWhenQdrantIsDown(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	a := e.AddFile(t, uuid.Nil, "a.txt", "um")
	seq := e.Changes.Append(e.Space, a.NodeID, changes.NodeCreated)

	dead, err := qdrant.NewClient(&qdrant.Config{Host: "127.0.0.1", Port: 1, SkipCompatibilityCheck: true})
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dead.Close() }()
	down := index.NewSyncer(index.SyncerDeps{Store: e.Store, Writer: index.NewWriter(dead), Source: e.Source,
		Changes: e.Changes, Catalog: e.Catalog, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if _, err := down.SyncOnce(ctx, 500); err == nil {
		t.Fatal("SyncOnce with Qdrant down must fail")
	}
	if c := cursorOf(t, e, tg.ID); c != 0 {
		t.Fatalf("cursor moved to %d while Qdrant was down", c)
	}
	if _, err := e.Syncer.SyncOnce(ctx, 500); err != nil || cursorOf(t, e, tg.ID) != seq {
		t.Errorf("after Qdrant is back: %v, cursor %d", err, cursorOf(t, e, tg.ID))
	}
}

func TestSyncOneBrokenTargetDoesNotHoldBackTheOthers(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	lost := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	building := e.AddTarget(t, indextest.TargetSpec{State: index.StateBuilding, Model: testModel})
	if err := e.Writer.DropCollections(ctx, lost); err != nil { // as after restoring a backup into an empty Qdrant
		t.Fatal(err)
	}
	a := e.AddFile(t, uuid.Nil, "a.txt", "um")
	seq := e.Changes.Append(e.Space, a.NodeID, changes.NodeCreated)
	if _, err := e.Syncer.SyncOnce(ctx, 500); err == nil {
		t.Error("the target without collections must report its error")
	}
	if l, b := cursorOf(t, e, lost.ID), cursorOf(t, e, building.ID); l != 0 || b != seq {
		t.Errorf("cursors: lost %d, building %d; want 0 and %d", l, b, seq)
	}
}

func TestSyncSkipsANodeThatAlwaysFails(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	bad := e.AddFile(t, uuid.Nil, "bad.txt", "x")
	good := e.AddFile(t, uuid.Nil, "good.txt", "y")
	e.Source.FailFor(bad.NodeID, errors.New("analysis document cannot be decoded"))
	e.Changes.Append(e.Space, bad.NodeID, changes.NodeCreated)
	last := e.Changes.Append(e.Space, good.NodeID, changes.NodeCreated)

	var logs bytes.Buffer
	s := index.NewSyncer(index.SyncerDeps{Store: e.Store, Writer: e.Writer, Source: e.Source, Changes: e.Changes,
		Catalog: e.Catalog, Logger: slog.New(slog.NewJSONHandler(&logs, nil))})
	if _, err := s.SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}
	if cursorOf(t, e, tg.ID) != last || len(e.Points(t, tg.ChunksCollection, good.NodeID)) == 0 {
		t.Error("one broken node must not hold back the others")
	}
	if !strings.Contains(logs.String(), bad.NodeID.String()) {
		t.Errorf("the skipped node must be logged: %s", logs.String())
	}
}

func TestSyncReportsDenseWork(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	sparse := e.AddTarget(t, indextest.TargetSpec{State: index.StateBuilding})
	a := e.AddFile(t, uuid.Nil, "a.txt", "um")
	e.Changes.Append(e.Space, a.NodeID, changes.NodeCreated)
	var got []uuid.UUID
	s := index.NewSyncer(index.SyncerDeps{Store: e.Store, Writer: e.Writer, Source: e.Source, Changes: e.Changes,
		Catalog: e.Catalog, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		OnDenseWork: func(id uuid.UUID) { got = append(got, id) }})
	if _, err := s.SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []uuid.UUID{tg.ID}) || slices.Contains(got, sparse.ID) {
		t.Errorf("OnDenseWork = %v; want only the target with a model", got)
	}
}

// A folder renamed inside a folder in the trash keeps the files below it trashed: the expansion
// takes the trash state of the folder's own ancestors too.
func TestFolderRenamedInsideTheTrashKeepsItsFilesTrashed(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	old := e.AddFolder(t, uuid.Nil, "Antigos")
	docs := e.AddFolder(t, old, "Documentos")
	f := e.AddFile(t, docs, "f.txt", "um")
	trashed := e.Source.Get(old)
	trashed.TrashedAt = ptr(time.Now())
	e.Source.Put(trashed)
	e.Changes.Append(e.Space, f.NodeID, changes.NodeCreated)
	renamed := e.Source.Get(docs)
	renamed.Name = "Docs"
	e.Source.Put(renamed)
	e.Changes.Append(e.Space, docs, changes.NodeUpdated)
	if _, err := e.Syncer.SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}
	for id, p := range e.Points(t, tg.ChunksCollection, f.NodeID) {
		if !p["trashed"].GetBoolValue() || p["path"].GetStringValue() != "/Antigos/Docs/f.txt" {
			t.Errorf("point %s: trashed %v, path %q", id, p["trashed"].GetBoolValue(), p["path"].GetStringValue())
		}
	}
}

// Qdrant lost points of a node while Postgres kept their rows (an older Qdrant backup restored,
// points deleted by hand): the next change of the node writes them again, instead of stopping the
// target's sync at that change for good.
func TestSyncRewritesPointsQdrantLost(t *testing.T) {
	ctx := context.Background()
	e := indextest.NewEnv(t)
	tg := e.AddTarget(t, indextest.TargetSpec{State: index.StateActive, Model: testModel})
	a := e.AddFile(t, uuid.Nil, "a.txt", "primeiro trecho", "segundo trecho")
	e.Changes.Append(e.Space, a.NodeID, changes.NodeCreated)
	if _, err := e.Syncer.SyncOnce(ctx, 500); err != nil {
		t.Fatal(err)
	}
	e.MarkAllDense(t, tg, a.NodeID)
	lost, kept := a.Chunks[0].ID, a.Chunks[1].ID
	if err := e.Writer.Delete(ctx, tg.FilesCollection, []uuid.UUID{a.NodeID}); err != nil {
		t.Fatal(err)
	}
	if err := e.Writer.Delete(ctx, tg.ChunksCollection, []uuid.UUID{lost}); err != nil {
		t.Fatal(err)
	}
	d := e.Source.Get(a.NodeID)
	d.Name = "a-renomeado.txt"
	e.Source.Put(d)
	e.Changes.Append(e.Space, a.NodeID, changes.NodeUpdated)
	b := e.AddFile(t, uuid.Nil, "b.txt", "terceiro")
	last := e.Changes.Append(e.Space, b.NodeID, changes.NodeCreated)

	if _, err := e.Syncer.SyncOnce(ctx, 500); err != nil {
		t.Fatalf("SyncOnce: %v", err)
	}
	if c := cursorOf(t, e, tg.ID); c != last {
		t.Errorf("cursor = %d, want %d: the sync must go past the node", c, last)
	}
	if got := e.Points(t, tg.FilesCollection, a.NodeID)[a.NodeID]["name"].GetStringValue(); got != "a-renomeado.txt" {
		t.Errorf("file point name = %q, want the new name", got)
	}
	if _, ok := e.Points(t, tg.ChunksCollection, a.NodeID)[lost]; !ok {
		t.Error("the lost chunk point was not written again")
	}
	rows := e.Rows(t, tg.ID, a.NodeID)
	if r := rows[lost]; r.DenseHash != "" {
		t.Errorf("the rewritten point waits for its vector: %+v", r)
	}
	if r := rows[kept]; r.DenseHash == "" || !e.HasDense(t, tg.ChunksCollection, index.VectorDense, kept) {
		t.Errorf("an intact point keeps its vector: %+v", r)
	}
	if len(e.Points(t, tg.ChunksCollection, b.NodeID)) == 0 {
		t.Error("the change after the repaired node was not applied")
	}
}

func TestSkippable(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"unreadable data", errors.New("pipeline: decode the probe artifact"), true},
		{"a document Qdrant refuses", status.Error(codes.InvalidArgument, "bad payload"), true},
		{"a point still missing after the repair", fmt.Errorf("index: set: %w", status.Error(codes.NotFound, "Not found: No point with id 1 found")), true},
		{"a missing collection", status.Error(codes.NotFound, "Not found: Collection `c` doesn't exist!"), false},
		{"Qdrant down", status.Error(codes.Unavailable, "connection refused"), false},
		{"cancelled", fmt.Errorf("index: %w", context.Canceled), false},
	}
	for _, tc := range cases {
		if got := index.Skippable(tc.err); got != tc.want {
			t.Errorf("%s: skippable = %v, want %v", tc.name, got, tc.want)
		}
	}
}
