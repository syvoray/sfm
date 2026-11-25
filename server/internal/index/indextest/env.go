// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package indextest

import (
	"context"
	"log/slog"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/qdrant/go-client/qdrant"

	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/lexical"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
	"github.com/syvoray/sfm/server/internal/testutil/qdranttest"
)

// Env is a migrated database, a Qdrant prefix of its own, a FakeSource with a space root, and the
// index parts built on them.
type Env struct {
	Store   *store.Store
	Qdrant  *qdrant.Client
	Prefix  string
	Writer  *index.Writer
	Catalog *index.Catalog
	Syncer  *index.Syncer
	Source  *FakeSource
	Changes *FakeChanges
	Space   uuid.UUID
	Root    uuid.UUID // the space root, a folder stored in Source
}

// TargetSpec describes a target for AddTarget.
type TargetSpec struct {
	State    index.State
	Model    index.Model // zero value: a sparse-only target
	CopyFrom uuid.UUID
	Cursor   int64
}

// NewEnv builds the environment; everything it creates goes away with the test.
func NewEnv(t testing.TB) *Env {
	t.Helper()
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)
	if _, err := store.Migrate(ctx, dsn); err != nil {
		t.Fatalf("indextest: migrate: %v", err)
	}
	st, err := store.Open(ctx, dsn, 10*time.Second)
	if err != nil {
		t.Fatalf("indextest: open the store: %v", err)
	}
	t.Cleanup(st.Close)
	qc, prefix := qdranttest.New(t)
	e := &Env{
		Store: st, Qdrant: qc, Prefix: prefix, Writer: index.NewWriter(qc),
		Catalog: index.NewCatalog(st.Queries(), prefix, nil), Source: NewFakeSource(), Changes: NewFakeChanges(),
		Space: uuid.Must(uuid.NewV7()), Root: uuid.Must(uuid.NewV7()),
	}
	e.Source.Put(index.FileDoc{NodeID: e.Root, SpaceID: e.Space, Folder: true})
	e.Syncer = index.NewSyncer(index.SyncerDeps{
		Store: st, Writer: e.Writer, Source: e.Source, Changes: e.Changes, Catalog: e.Catalog, Logger: slog.New(slog.DiscardHandler),
	})
	return e
}

// AddTarget inserts the row and creates the collections of a new target.
func (e *Env) AddTarget(t testing.TB, s TargetSpec) index.Target {
	t.Helper()
	ctx := context.Background()
	q := e.Store.Queries()
	gen, err := q.NextIndexTargetGeneration(ctx)
	if err != nil {
		t.Fatalf("indextest: generation: %v", err)
	}
	fp := index.Fingerprint(s.Model)
	filesColl, chunksColl := index.CollectionNames(e.Prefix, fp, gen)
	id := uuid.Must(uuid.NewV7())
	if err := q.InsertIndexTarget(ctx, db.InsertIndexTargetParams{
		ID: id, Generation: gen, State: string(s.State), Fingerprint: fp,
		SchemaVersion: index.SchemaVersion, TokenizerVersion: lexical.Version,
		EmbedModelID: s.Model.ID, EmbedFamily: s.Model.Family, EmbedDimension: int32(s.Model.Dimension),
		EmbedFormatVersion: s.Model.FormatVersion, Quantization: "scalar",
		FilesCollection: filesColl, ChunksCollection: chunksColl, Canary: []byte(`[]`),
		CursorSeq: s.Cursor, CopyFromID: s.CopyFrom,
	}); err != nil {
		t.Fatalf("indextest: insert target: %v", err)
	}
	target := e.target(t, id)
	if err := e.Writer.CreateCollections(ctx, target); err != nil {
		t.Fatalf("indextest: collections: %v", err)
	}
	return target
}

// target reads a target from the catalog.
func (e *Env) target(t testing.TB, id uuid.UUID) index.Target {
	t.Helper()
	ts, err := e.Catalog.List(context.Background())
	if err != nil {
		t.Fatalf("indextest: list targets: %v", err)
	}
	for _, tg := range ts {
		if tg.ID == id {
			return tg
		}
	}
	t.Fatalf("indextest: target %s is not listed", id)
	return index.Target{}
}

// AddFolder stores a folder under parent (uuid.Nil: the space root).
func (e *Env) AddFolder(t testing.TB, parent uuid.UUID, name string) uuid.UUID {
	t.Helper()
	if parent == uuid.Nil {
		parent = e.Root
	}
	id := uuid.Must(uuid.NewV7())
	e.Source.Put(index.FileDoc{NodeID: id, SpaceID: e.Space, Folder: true, ParentID: parent, Name: name})
	return id
}

// AddFile stores a file under parent (uuid.Nil: the space root) with one content chunk per text,
// of the current version, and returns it as Source.FileDoc sees it.
func (e *Env) AddFile(t testing.TB, parent uuid.UUID, name string, texts ...string) index.FileDoc {
	t.Helper()
	if parent == uuid.Nil {
		parent = e.Root
	}
	id, version := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	now := time.Now().UTC().Truncate(time.Second)
	d := index.FileDoc{
		NodeID: id, SpaceID: e.Space, ParentID: parent, Name: name, CreatedAt: now, UpdatedAt: now,
		Version:   files.Version{ID: version, NodeID: id, VersionNo: 1, MIME: "text/plain", CreatedAt: now},
		MediaKind: "document",
		Probe:     &pipeline.Probe{MediaKind: "document", Extension: strings.ToLower(strings.TrimPrefix(path.Ext(name), "."))},
	}
	for i, text := range texts {
		d.Chunks = append(d.Chunks, pipeline.Chunk{
			ID: uuid.New(), NodeID: id, VersionID: &version, Kind: pipeline.ChunkContent, Ordinal: i, Text: text,
		})
	}
	e.Source.Put(d)
	got, err := e.Source.FileDoc(context.Background(), id)
	if err != nil {
		t.Fatalf("indextest: read the file back: %v", err)
	}
	return got
}

// Reconcile runs Syncer.Reconcile under the target lock.
func (e *Env) Reconcile(t testing.TB, tg index.Target, nodeID uuid.UUID, seq int64) (denseWork bool) {
	t.Helper()
	ctx := context.Background()
	if err := index.WithTargetLock(ctx, e.Store, tg.ID, func(_ pgx.Tx, q *db.Queries) error {
		var err error
		denseWork, err = e.Syncer.Reconcile(ctx, q, tg, nodeID, seq, index.PriorityNormal)
		return err
	}); err != nil {
		t.Fatalf("indextest: reconcile %s: %v", nodeID, err)
	}
	return denseWork
}

// Points returns the payloads of a collection's points whose node_id is nodeID, by point id.
func (e *Env) Points(t testing.TB, collection string, nodeID uuid.UUID) map[uuid.UUID]map[string]*qdrant.Value {
	t.Helper()
	out := map[uuid.UUID]map[string]*qdrant.Value{}
	var offset *qdrant.PointId
	for {
		points, next, err := e.Qdrant.ScrollAndOffset(context.Background(), &qdrant.ScrollPoints{
			CollectionName: collection, Offset: offset, Limit: qdrant.PtrOf(uint32(1000)),
			Filter:      &qdrant.Filter{Must: []*qdrant.Condition{qdrant.NewMatch("node_id", nodeID.String())}},
			WithPayload: qdrant.NewWithPayload(true),
		})
		if err != nil {
			t.Fatalf("indextest: scroll %s: %v", collection, err)
		}
		for _, p := range points {
			out[uuid.MustParse(p.GetId().GetUuid())] = p.GetPayload()
		}
		if next == nil || len(points) == 0 {
			return out
		}
		offset = next
	}
}

// HasDense reports whether a point has the named dense vector.
func (e *Env) HasDense(t testing.TB, collection, denseName string, id uuid.UUID) bool {
	t.Helper()
	got, err := e.Writer.Dense(context.Background(), collection, denseName, []uuid.UUID{id})
	if err != nil {
		t.Fatalf("indextest: dense vector of %s: %v", id, err)
	}
	return len(got[id]) > 0
}

// Rows returns the index_points rows of a node, by point id.
func (e *Env) Rows(t testing.TB, target, nodeID uuid.UUID) map[uuid.UUID]db.ListIndexPointsForNodeRow {
	t.Helper()
	rows, err := e.Store.Queries().ListIndexPointsForNode(context.Background(), db.ListIndexPointsForNodeParams{TargetID: target, NodeID: nodeID})
	if err != nil {
		t.Fatalf("indextest: rows of %s: %v", nodeID, err)
	}
	out := make(map[uuid.UUID]db.ListIndexPointsForNodeRow, len(rows))
	for _, r := range rows {
		out[r.PointID] = r
	}
	return out
}

// MarkAllDense gives every point of a node a dense vector (all ones) and marks it done, as the
// backfill would.
func (e *Env) MarkAllDense(t testing.TB, tg index.Target, nodeID uuid.UUID) {
	t.Helper()
	ctx := context.Background()
	ones := make([]float32, tg.Model.Dimension)
	for i := range ones {
		ones[i] = 1
	}
	rows := e.Rows(t, tg.ID, nodeID)
	vectors := map[uuid.UUID][]float32{}
	var ids []uuid.UUID
	var hashes []string
	for id, r := range rows {
		vectors[id] = ones
		ids, hashes = append(ids, id), append(hashes, r.ContentHash)
		if r.Kind == "card" {
			if err := e.Writer.SetDense(ctx, tg.FilesCollection, index.VectorCard, map[uuid.UUID][]float32{nodeID: ones}); err != nil {
				t.Fatalf("indextest: card vector: %v", err)
			}
		}
	}
	if err := e.Writer.SetDense(ctx, tg.ChunksCollection, index.VectorDense, vectors); err != nil {
		t.Fatalf("indextest: dense vectors: %v", err)
	}
	if _, err := e.Store.Queries().MarkDenseDone(ctx, db.MarkDenseDoneParams{TargetID: tg.ID, PointIds: ids, ContentHashes: hashes}); err != nil {
		t.Fatalf("indextest: mark dense done: %v", err)
	}
}
