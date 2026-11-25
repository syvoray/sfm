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

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/fakeai"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/pipeline"
)

// Corpus is a small index built with the real index package over a FakeSource and the fake AI:
// an active target with the fake embedding model, two spaces with their roots.
type Corpus struct {
	*Env
	AI         *ai.Service
	Fake       *fakeai.Server
	Manager    *index.Manager
	Active     index.Target
	OtherSpace uuid.UUID
	OtherRoot  uuid.UUID
}

// CorpusFile describes a file for Add.
type CorpusFile struct {
	Space     uuid.UUID // uuid.Nil: Env.Space
	Parent    uuid.UUID // uuid.Nil: the space's root
	Name      string
	MediaKind string // "document" when empty
	Category  string
	Tags      []string
	Texts     []string // one content chunk each
	Trashed   bool
	CreatedAt time.Time // zero: now
	NoDense   bool      // leave the dense vectors for later (coverage below 1)
}

// NewCorpus builds the corpus: the environment, the fake AI and the index manager with its active
// target.
func NewCorpus(t testing.TB) *Corpus {
	t.Helper()
	e := NewEnv(t)
	svc, fake := fakeai.NewService(t, e.Store)
	m := index.NewManager(index.Deps{
		Store: e.Store, Qdrant: e.Qdrant, AI: svc, Source: e.Source, Changes: e.Changes, Logger: slog.New(slog.DiscardHandler),
	}, index.Config{Prefix: e.Prefix})
	active, err := m.EnsureActive(context.Background())
	if err != nil {
		t.Fatalf("indextest: the active target: %v", err)
	}
	c := &Corpus{Env: e, AI: svc, Fake: fake, Manager: m, Active: active,
		OtherSpace: uuid.Must(uuid.NewV7()), OtherRoot: uuid.Must(uuid.NewV7())}
	e.Source.Put(index.FileDoc{NodeID: c.OtherRoot, SpaceID: c.OtherSpace, Folder: true})
	return c
}

// root is the root of a space (uuid.Nil: Env.Space).
func (c *Corpus) root(space uuid.UUID) (uuid.UUID, uuid.UUID) {
	if space == uuid.Nil || space == c.Space {
		return c.Space, c.Root
	}
	return space, c.OtherRoot
}

// Folder stores a folder (space uuid.Nil: Env.Space; parent uuid.Nil: the space's root).
func (c *Corpus) Folder(t testing.TB, space, parent uuid.UUID, name string) uuid.UUID {
	t.Helper()
	space, root := c.root(space)
	if parent == uuid.Nil {
		parent = root
	}
	id := uuid.Must(uuid.NewV7())
	c.Source.Put(index.FileDoc{NodeID: id, SpaceID: space, Folder: true, ParentID: parent, Name: name})
	return id
}

// Add stores the file, syncs it into the active target and, unless NoDense, computes its vectors.
func (c *Corpus) Add(t testing.TB, f CorpusFile) index.FileDoc {
	t.Helper()
	ctx := context.Background()
	space, root := c.root(f.Space)
	parent := f.Parent
	if parent == uuid.Nil {
		parent = root
	}
	kind := f.MediaKind
	if kind == "" {
		kind = "document"
	}
	created := f.CreatedAt
	if created.IsZero() {
		created = time.Now().UTC().Truncate(time.Second)
	}
	id, version := uuid.Must(uuid.NewV7()), uuid.Must(uuid.NewV7())
	d := index.FileDoc{
		NodeID: id, SpaceID: space, ParentID: parent, Name: f.Name, CreatedAt: created, UpdatedAt: created,
		Version:   files.Version{ID: version, NodeID: id, VersionNo: 1, MIME: "text/plain", CreatedAt: created},
		MediaKind: kind, Category: f.Category,
		Probe: &pipeline.Probe{MediaKind: kind, Extension: strings.ToLower(strings.TrimPrefix(path.Ext(f.Name), "."))},
	}
	for _, tag := range f.Tags {
		d.Tags = append(d.Tags, files.Tag{Name: tag, Source: "user"})
	}
	if f.Trashed {
		at := created
		d.TrashedAt = &at
	}
	for i, text := range f.Texts {
		d.Chunks = append(d.Chunks, pipeline.Chunk{ID: uuid.New(), NodeID: id, VersionID: &version, Kind: pipeline.ChunkContent, Ordinal: i, Text: text})
	}
	c.Source.Put(d)
	c.Changes.Append(space, id, changes.NodeCreated)
	if _, err := c.Manager.Syncer().SyncOnce(ctx, 500); err != nil {
		t.Fatalf("indextest: sync %s: %v", f.Name, err)
	}
	if f.NoDense {
		if _, err := c.Store.Queries().RefreshIndexTargetStats(ctx, c.Active.ID); err != nil {
			t.Fatalf("indextest: refresh the coverage: %v", err)
		}
	} else if _, err := c.Manager.Backfill().RunOnce(ctx, c.Active.ID, time.Minute); err != nil {
		t.Fatalf("indextest: embed %s: %v", f.Name, err)
	}
	got, err := c.Source.FileDoc(ctx, id)
	if err != nil {
		t.Fatalf("indextest: read %s back: %v", f.Name, err)
	}
	return got
}
