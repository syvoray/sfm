// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/analysis"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/notes"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// ErrGone reports a node that no longer exists.
var ErrGone = errors.New("index: the node is gone")

// SubtreeFile is a file below a folder, as seen from that folder.
type SubtreeFile struct {
	NodeID   uuid.UUID
	RelIDs   []uuid.UUID // folders strictly below the folder, down to the file's parent
	RelNames []string    // names from just below the folder down to the file itself
	Trashed  bool        // the file or a folder of RelIDs is in the trash
}

// Source reads what the index materialises.
type Source interface {
	FileDoc(ctx context.Context, nodeID uuid.UUID) (FileDoc, error) // ErrGone when the node does not exist
	Subtree(ctx context.Context, folderID uuid.UUID) ([]SubtreeFile, error)
	FileNodesAfter(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) // every file, trashed too, id order
	CountFileNodes(ctx context.Context) (int64, error)
	ExistingNodes(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]bool, error)
	ChunksByIDs(ctx context.Context, ids []uuid.UUID) ([]pipeline.Chunk, error)
}

// The readers NewSource needs. *files.Service, *analysis.Store, *notes.Service, *pipeline.Runs,
// *pipeline.Artifacts and *pipeline.Chunks satisfy them with the contract's signatures.
type FilesReader interface {
	Node(ctx context.Context, nodeID uuid.UUID) (files.Node, error)
	CurrentVersion(ctx context.Context, nodeID uuid.UUID) (files.Version, error)
	Location(ctx context.Context, nodeID uuid.UUID) (path string, ancestors []uuid.UUID, err error)
	Tags(ctx context.Context, nodeID uuid.UUID) ([]files.Tag, error)
	FavoritedBy(ctx context.Context, nodeID uuid.UUID) ([]uuid.UUID, error)
}

type AnalysisReader interface {
	Get(ctx context.Context, nodeID uuid.UUID) (analysis.Analysis, bool, error)
}

type NotesReader interface {
	ForNode(ctx context.Context, nodeID uuid.UUID) ([]notes.Note, error)
}

type RunsReader interface {
	Get(ctx context.Context, versionID uuid.UUID) (pipeline.Run, bool, error)
}

type ArtifactsReader interface {
	Get(ctx context.Context, versionID uuid.UUID, kind string, out any) (found bool, err error)
}

type ChunksReader interface {
	ForNode(ctx context.Context, nodeID uuid.UUID) ([]pipeline.Chunk, error)
	ByIDs(ctx context.Context, ids []uuid.UUID) ([]pipeline.Chunk, error)
}

// SourceDeps are the readers of a Source.
type SourceDeps struct {
	Files     FilesReader
	Analyses  AnalysisReader
	Notes     NotesReader
	Runs      RunsReader
	Artifacts ArtifactsReader
	Chunks    ChunksReader
	Queries   *db.Queries // index_nodes.sql
}

// NewSource reads the index's documents through d.
func NewSource(d SourceDeps) Source { return &source{d: d} }

type source struct{ d SourceDeps }

// FileDoc reads a node. Only the chunks of the current version and of the notes are kept (spec
// §8.2: only the current version is indexed).
func (s *source) FileDoc(ctx context.Context, nodeID uuid.UUID) (FileDoc, error) {
	n, err := s.d.Files.Node(ctx, nodeID)
	if err != nil {
		return FileDoc{}, gone(nodeID, err)
	}
	path, ancestors, err := s.d.Files.Location(ctx, nodeID)
	if err != nil {
		return FileDoc{}, gone(nodeID, err)
	}
	trashed, err := s.d.Queries.EffectiveTrashed(ctx, nodeID)
	if err != nil {
		return FileDoc{}, fmt.Errorf("index: is node %s in the trash: %w", nodeID, err)
	}
	if n.Kind == files.KindFolder {
		return FileDoc{NodeID: n.ID, SpaceID: n.SpaceID, Folder: true, Path: path, Ancestors: ancestors, Trashed: trashed}, nil
	}
	d := FileDoc{
		NodeID: n.ID, SpaceID: n.SpaceID, Path: path, Ancestors: ancestors, Name: n.Name, OwnerID: n.CreatedBy,
		CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt, TrashedAt: n.TrashedAt, Trashed: trashed,
	}
	if n.ParentID != nil {
		d.ParentID = *n.ParentID
	}
	if d.Version, err = s.d.Files.CurrentVersion(ctx, nodeID); err != nil {
		return FileDoc{}, gone(nodeID, err)
	}
	labels, err := s.d.Queries.VersionLabels(ctx, d.Version.ID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return FileDoc{}, fmt.Errorf("index: labels of version %s: %w", d.Version.ID, err)
	}
	d.MediaKind, d.Category = labels.MediaKind, labels.Category
	if d.Tags, err = s.d.Files.Tags(ctx, nodeID); err != nil {
		return FileDoc{}, fmt.Errorf("index: tags of %s: %w", nodeID, err)
	}
	if d.FavoritedBy, err = s.d.Files.FavoritedBy(ctx, nodeID); err != nil {
		return FileDoc{}, fmt.Errorf("index: favorites of %s: %w", nodeID, err)
	}
	a, found, err := s.d.Analyses.Get(ctx, nodeID)
	if err != nil {
		return FileDoc{}, fmt.Errorf("index: analysis of %s: %w", nodeID, err)
	}
	if found {
		d.Analysis = &a
	}
	if d.Notes, err = s.d.Notes.ForNode(ctx, nodeID); err != nil {
		return FileDoc{}, fmt.Errorf("index: notes of %s: %w", nodeID, err)
	}
	var p pipeline.Probe
	found, err = s.d.Artifacts.Get(ctx, d.Version.ID, pipeline.ArtifactProbe, &p)
	if err != nil {
		return FileDoc{}, fmt.Errorf("index: probe of %s: %w", nodeID, err)
	}
	if found {
		d.Probe = &p
	}
	run, found, err := s.d.Runs.Get(ctx, d.Version.ID)
	if err != nil {
		return FileDoc{}, fmt.Errorf("index: pipeline run of %s: %w", nodeID, err)
	}
	if found {
		d.Run = &run
	}
	chunks, err := s.d.Chunks.ForNode(ctx, nodeID)
	if err != nil {
		return FileDoc{}, fmt.Errorf("index: chunks of %s: %w", nodeID, err)
	}
	for _, c := range chunks {
		if (c.VersionID != nil && *c.VersionID == d.Version.ID) || c.NoteID != nil {
			d.Chunks = append(d.Chunks, c)
		}
	}
	return d, nil
}

// gone turns the NotFound of a reader into ErrGone.
func gone(nodeID uuid.UUID, err error) error {
	var ae *apperr.Error
	if errors.As(err, &ae) && ae.Kind == apperr.NotFound {
		return fmt.Errorf("index: node %s: %w", nodeID, ErrGone)
	}
	return fmt.Errorf("index: node %s: %w", nodeID, err)
}

func (s *source) Subtree(ctx context.Context, folderID uuid.UUID) ([]SubtreeFile, error) {
	rows, err := s.d.Queries.ListSubtreeFiles(ctx, folderID)
	if err != nil {
		return nil, fmt.Errorf("index: files below %s: %w", folderID, err)
	}
	out := make([]SubtreeFile, len(rows))
	for i, r := range rows {
		out[i] = SubtreeFile{NodeID: r.ID, RelIDs: r.RelIds, RelNames: r.RelNames, Trashed: r.Trashed}
	}
	return out, nil
}

func (s *source) FileNodesAfter(ctx context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	ids, err := s.d.Queries.ListFileNodesAfter(ctx, db.ListFileNodesAfterParams{After: after, MaxRows: int32(limit)})
	if err != nil {
		return nil, fmt.Errorf("index: files after %s: %w", after, err)
	}
	return ids, nil
}

func (s *source) CountFileNodes(ctx context.Context) (int64, error) {
	n, err := s.d.Queries.CountFileNodes(ctx)
	if err != nil {
		return 0, fmt.Errorf("index: count the files: %w", err)
	}
	return n, nil
}

func (s *source) ExistingNodes(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	found, err := s.d.Queries.ExistingNodes(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("index: which nodes exist: %w", err)
	}
	m := make(map[uuid.UUID]bool, len(found))
	for _, id := range found {
		m[id] = true
	}
	return m, nil
}

func (s *source) ChunksByIDs(ctx context.Context, ids []uuid.UUID) ([]pipeline.Chunk, error) {
	chunks, err := s.d.Chunks.ByIDs(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("index: chunks by id: %w", err)
	}
	return chunks, nil
}
