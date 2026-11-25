// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/analysis"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/index/indextest"
	"github.com/syvoray/sfm/server/internal/notes"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/store/db"
)

type fakeFilesReader struct {
	node      files.Node
	version   files.Version
	path      string
	ancestors []uuid.UUID
	missing   bool
}

func (f fakeFilesReader) Node(_ context.Context, id uuid.UUID) (files.Node, error) {
	if f.missing {
		return files.Node{}, apperr.New(apperr.NotFound, "not_found", "no such node")
	}
	return f.node, nil
}
func (f fakeFilesReader) CurrentVersion(context.Context, uuid.UUID) (files.Version, error) {
	return f.version, nil
}
func (f fakeFilesReader) Location(context.Context, uuid.UUID) (string, []uuid.UUID, error) {
	return f.path, f.ancestors, nil
}
func (f fakeFilesReader) Tags(context.Context, uuid.UUID) ([]files.Tag, error) {
	return []files.Tag{{Name: "aluguel", Source: "user"}}, nil
}
func (f fakeFilesReader) FavoritedBy(context.Context, uuid.UUID) ([]uuid.UUID, error) {
	return nil, nil
}

type fakeAnalyses struct{ a *analysis.Analysis }

func (f fakeAnalyses) Get(context.Context, uuid.UUID) (analysis.Analysis, bool, error) {
	if f.a == nil {
		return analysis.Analysis{}, false, nil
	}
	return *f.a, true, nil
}

type fakeNotes struct{ n []notes.Note }

func (f fakeNotes) ForNode(context.Context, uuid.UUID) ([]notes.Note, error) { return f.n, nil }

type fakeRuns struct{}

func (fakeRuns) Get(_ context.Context, v uuid.UUID) (pipeline.Run, bool, error) {
	return pipeline.Run{VersionID: v, Status: "partial"}, true, nil
}

type fakeArtifacts struct{ probe *pipeline.Probe }

func (f fakeArtifacts) Get(_ context.Context, _ uuid.UUID, kind string, out any) (bool, error) {
	if kind != "probe" || f.probe == nil {
		return false, nil
	}
	b, _ := json.Marshal(f.probe)
	return true, json.Unmarshal(b, out)
}

type fakeChunks struct{ c []pipeline.Chunk }

func (f fakeChunks) ForNode(context.Context, uuid.UUID) ([]pipeline.Chunk, error) { return f.c, nil }
func (f fakeChunks) ByIDs(_ context.Context, ids []uuid.UUID) ([]pipeline.Chunk, error) {
	var out []pipeline.Chunk
	for _, c := range f.c {
		if slices.Contains(ids, c.ID) {
			out = append(out, c)
		}
	}
	return out, nil
}

func TestSourceAssemblesFileDoc(t *testing.T) {
	ctx := context.Background()
	nt := indextest.NewNodeTable(t)
	space := uuid.New()
	root := nt.Folder(t, space, uuid.Nil, "")
	docs := nt.Folder(t, space, root, "Documentos")
	file := nt.File(t, space, docs, "contrato.pdf")
	nt.Trash(t, docs)

	current, old, note := uuid.New(), uuid.New(), uuid.New()
	nt.Labels(t, current, file, "document", "legal")
	chunks := []pipeline.Chunk{
		{ID: uuid.New(), NodeID: file, VersionID: &current, Kind: pipeline.ChunkContent, Text: "atual"},
		{ID: uuid.New(), NodeID: file, VersionID: &old, Kind: pipeline.ChunkContent, Text: "versão antiga"},
		{ID: uuid.New(), NodeID: file, NoteID: &note, Kind: pipeline.ChunkNote, Text: "nota"},
	}
	src := index.NewSource(index.SourceDeps{
		Files: fakeFilesReader{
			node:    files.Node{ID: file, SpaceID: space, ParentID: &docs, Kind: files.KindFile, Name: "contrato.pdf"},
			version: files.Version{ID: current, NodeID: file, VersionNo: 2, MIME: "application/pdf"},
			path:    "/Documentos/contrato.pdf", ancestors: []uuid.UUID{root, docs},
		},
		Analyses:  fakeAnalyses{a: &analysis.Analysis{Title: "Contrato"}},
		Notes:     fakeNotes{n: []notes.Note{{ID: note, Text: "nota"}}},
		Runs:      fakeRuns{},
		Artifacts: fakeArtifacts{probe: &pipeline.Probe{MediaKind: "document", Extension: "pdf"}},
		Chunks:    fakeChunks{c: chunks},
		Queries:   nt.Queries(),
	})
	d, err := src.FileDoc(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	if d.Folder || d.SpaceID != space || d.ParentID != docs || d.Path != "/Documentos/contrato.pdf" ||
		!slices.Equal(d.Ancestors, []uuid.UUID{root, docs}) || d.Name != "contrato.pdf" {
		t.Errorf("node fields = %+v", d)
	}
	if !d.Trashed {
		t.Error("a file inside a folder in the trash is trashed")
	}
	if d.Version.ID != current || d.Probe == nil || d.Probe.MediaKind != "document" || d.Run == nil ||
		d.Run.Status != "partial" || d.Analysis == nil || d.Analysis.Title != "Contrato" ||
		len(d.Tags) != 1 || len(d.Notes) != 1 {
		t.Errorf("sources = %+v", d)
	}
	if d.MediaKind != "document" || d.Category != "legal" {
		t.Errorf("labels = %q, %q; want the current version's file_versions columns", d.MediaKind, d.Category)
	}
	if len(d.Chunks) != 2 || d.Chunks[0].Text != "atual" || d.Chunks[1].Text != "nota" {
		t.Errorf("chunks = %+v; want the current version's and the note's only", d.Chunks)
	}
}

func TestSourceMissingNodeIsGone(t *testing.T) {
	src := index.NewSource(index.SourceDeps{Files: fakeFilesReader{missing: true}, Queries: indextest.NewNodeTable(t).Queries()})
	if _, err := src.FileDoc(context.Background(), uuid.New()); !errors.Is(err, index.ErrGone) {
		t.Errorf("err = %v, want index.ErrGone", err)
	}
}

func TestSourceFolderDoc(t *testing.T) {
	nt := indextest.NewNodeTable(t)
	space := uuid.New()
	root := nt.Folder(t, space, uuid.Nil, "")
	f := nt.Folder(t, space, root, "Fotos")
	src := index.NewSource(index.SourceDeps{
		Files:   fakeFilesReader{node: files.Node{ID: f, SpaceID: space, ParentID: &root, Kind: files.KindFolder, Name: "Fotos"}, path: "/Fotos", ancestors: []uuid.UUID{root}},
		Queries: nt.Queries(),
	})
	d, err := src.FileDoc(context.Background(), f)
	if err != nil || !d.Folder || d.Path != "/Fotos" || !slices.Equal(d.Ancestors, []uuid.UUID{root}) || d.Trashed {
		t.Errorf("folder doc = %+v, %v", d, err)
	}
}

func TestNodeQueries(t *testing.T) {
	ctx := context.Background()
	nt := indextest.NewNodeTable(t)
	q := nt.Queries()
	space, other := uuid.New(), uuid.New()
	root := nt.Folder(t, space, uuid.Nil, "")
	a := nt.Folder(t, space, root, "A")
	b := nt.Folder(t, space, a, "B")
	f1 := nt.File(t, space, a, "f1.txt")
	f2 := nt.File(t, space, b, "f2.txt")
	f3 := nt.File(t, space, root, "f3.txt")
	g := nt.File(t, other, nt.Folder(t, other, uuid.Nil, ""), "g.txt")
	nt.Trash(t, b)

	sub, err := q.ListSubtreeFiles(ctx, a)
	if err != nil || len(sub) != 2 {
		t.Fatalf("subtree = %+v, %v", sub, err)
	}
	if sub[0].ID != f1 || len(sub[0].RelIds) != 0 || !slices.Equal(sub[0].RelNames, []string{"f1.txt"}) || sub[0].Trashed {
		t.Errorf("f1 = %+v", sub[0])
	}
	if sub[1].ID != f2 || !slices.Equal(sub[1].RelIds, []uuid.UUID{b}) || !slices.Equal(sub[1].RelNames, []string{"B", "f2.txt"}) || !sub[1].Trashed {
		t.Errorf("f2 = %+v", sub[1])
	}
	for id, want := range map[uuid.UUID]bool{f1: false, f2: true, b: true, f3: false} {
		if got, err := q.EffectiveTrashed(ctx, id); err != nil || got != want {
			t.Errorf("EffectiveTrashed = %v, %v; want %v", got, err, want)
		}
	}
	all, _ := q.ListFileNodesAfter(ctx, db.ListFileNodesAfterParams{After: uuid.Nil, MaxRows: 10})
	if !slices.Equal(all, []uuid.UUID{f1, f2, f3, g}) {
		t.Errorf("files = %v", all)
	}
	page, _ := q.ListFileNodesAfter(ctx, db.ListFileNodesAfterParams{After: f1, MaxRows: 2})
	if !slices.Equal(page, []uuid.UUID{f2, f3}) {
		t.Errorf("page after f1 = %v", page)
	}
	if n, _ := q.CountFileNodes(ctx); n != 4 {
		t.Errorf("CountFileNodes = %d", n)
	}
	if got, _ := q.ExistingNodes(ctx, []uuid.UUID{f1, uuid.New()}); !slices.Equal(got, []uuid.UUID{f1}) {
		t.Errorf("ExistingNodes = %v", got)
	}
}
