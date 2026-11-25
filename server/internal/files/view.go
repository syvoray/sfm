// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package files

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/analysis"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// FileView is the Go form of the contract's File schema. Later plans add optional fields
// (P02 part B: pipeline; P05: analysis) and fill them in Hydrate.
type FileView struct {
	ID          uuid.UUID
	SpaceID     uuid.UUID
	ParentID    uuid.UUID
	Name        string
	Path        string // "/Documents/2023/contract.pdf"
	Size        int64
	MIME        string
	SHA256      string
	VersionID   uuid.UUID
	VersionNo   int
	ClientMTime *time.Time
	MediaKind   *string // nil until probe (P02 part B) calls SetMediaKind
	Category    *string // nil until analysis (P05) calls SetCategory
	CreatedBy   uuid.UUID
	CreatedAt   time.Time
	UpdatedAt   time.Time
	Favorite    bool              // of the principal
	Tags        []Tag             // visible tags, by NameKey; rejected AI tags are left out
	ContentURL  string            // "/v1/files/<id>/content?t=<token>" for the current version and the principal
	Pipeline    *PipelineView     // the current version's run; nil when it has none (P02 part B)
	Analysis    *analysis.Details // nil until the file is analysed or corrected (P05)
	NotesCount  int               // notes of the file, text and voice; 0 when it has none (P05)
}

// PipelineView is the Go form of the contract schema PipelineStatus.
type PipelineView struct {
	VersionID uuid.UUID
	Status    string // processing | ready | partial
	Stages    map[string]PipelineStageView
}

// PipelineStageView is one stage of a PipelineView.
type PipelineStageView struct {
	State     string
	Reason    string
	UpdatedAt time.Time
}

// PipelineLookup returns the pipeline of each given version that has one.
type PipelineLookup func(ctx context.Context, versionIDs []uuid.UUID) (map[uuid.UUID]PipelineView, error)

// SetPipelineLookup makes Hydrate fill FileView.Pipeline with one lookup per call; without it the
// field stays nil. The composition root installs pipeline.Runs.Lookup (files cannot import
// pipeline, which imports files).
func (s *Service) SetPipelineLookup(fn PipelineLookup) {
	s.pipelineMu.Lock()
	defer s.pipelineMu.Unlock()
	s.pipeline = fn
}

// Hydrate turns node ids into API-ready file views, in the same order, dropping ids the
// principal cannot read or that are trashed or gone. It reads the whole page in one query per
// kind of data.
func (s *Service) Hydrate(ctx context.Context, p auth.Principal, nodeIDs []uuid.UUID) ([]FileView, error) {
	if len(nodeIDs) == 0 {
		return []FileView{}, nil
	}
	q := s.st.Queries()
	spaces, err := s.AccessibleSpaces(ctx, p.UserID)
	if err != nil {
		return nil, err
	}
	rows, err := q.GetFileRows(ctx, db.GetFileRowsParams{NodeIds: nodeIDs, SpaceIds: spaces})
	if err != nil {
		return nil, fmt.Errorf("files: file rows: %w", err)
	}
	if len(rows) == 0 {
		return []FileView{}, nil
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	tagRows, err := q.ListTagsOfNodes(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("files: tags of files: %w", err)
	}
	tags := map[uuid.UUID][]Tag{}
	for _, t := range tagRows {
		tags[t.NodeID] = append(tags[t.NodeID], Tag{Name: t.Name, Source: t.Source})
	}
	favRows, err := q.ListFavoritesAmong(ctx, db.ListFavoritesAmongParams{UserID: p.UserID, NodeIds: ids})
	if err != nil {
		return nil, fmt.Errorf("files: favorites: %w", err)
	}
	favorite := make(map[uuid.UUID]bool, len(favRows))
	for _, id := range favRows {
		favorite[id] = true
	}
	chainRows, err := q.ListAncestorsOfNodes(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("files: paths: %w", err)
	}
	// Each chain runs from the space root (no name) down to the file itself.
	names := map[uuid.UUID][]string{}
	for _, a := range chainRows {
		names[a.StartID] = append(names[a.StartID], a.Name)
	}
	byID := make(map[uuid.UUID]FileView, len(rows))
	for _, r := range rows {
		chain := names[r.ID]
		path := "/"
		if len(chain) > 1 {
			path = "/" + strings.Join(chain[1:], "/")
		}
		ft := tags[r.ID]
		if ft == nil {
			ft = []Tag{}
		}
		byID[r.ID] = FileView{
			ID: r.ID, SpaceID: r.SpaceID, ParentID: deref(r.ParentID), Name: r.Name, Path: path,
			Size: r.Size, MIME: r.Mime, SHA256: r.BlobSha256, VersionID: r.VersionID, VersionNo: int(r.VersionNo),
			ClientMTime: r.ClientMtime, MediaKind: r.MediaKind, Category: r.Category,
			CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
			Favorite: favorite[r.ID], Tags: ft,
			ContentURL: "/v1/files/" + r.ID.String() + "/content?t=" + url.QueryEscape(s.signer.Token(p.UserID, r.ID, r.VersionID)),
		}
	}
	if err := s.fillPipelines(ctx, byID); err != nil {
		return nil, err
	}
	analyses, err := analysis.NewStore(s.st).DetailsMany(ctx, ids) // the whole page at once
	if err != nil {
		return nil, fmt.Errorf("files: analyses of files: %w", err)
	}
	for id, d := range analyses {
		if v, ok := byID[id]; ok {
			v.Analysis = &d
			byID[id] = v
		}
	}
	// A direct count: files cannot import notes, which imports files.
	counts, err := q.CountNotesByNodes(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("files: notes of files: %w", err)
	}
	for _, c := range counts {
		if v, ok := byID[c.NodeID]; ok {
			v.NotesCount = int(c.Notes)
			byID[c.NodeID] = v
		}
	}
	out := make([]FileView, 0, len(byID))
	for _, id := range nodeIDs {
		if v, ok := byID[id]; ok {
			out = append(out, v)
		}
	}
	return out, nil
}

// fillPipelines sets Pipeline on the views whose current version has a run, with one lookup.
func (s *Service) fillPipelines(ctx context.Context, byID map[uuid.UUID]FileView) error {
	s.pipelineMu.RLock()
	lookup := s.pipeline
	s.pipelineMu.RUnlock()
	if lookup == nil || len(byID) == 0 {
		return nil
	}
	versions := make([]uuid.UUID, 0, len(byID))
	for _, v := range byID {
		versions = append(versions, v.VersionID)
	}
	found, err := lookup(ctx, versions)
	if err != nil {
		return fmt.Errorf("files: pipeline of files: %w", err)
	}
	for id, v := range byID {
		if pv, ok := found[v.VersionID]; ok {
			v.Pipeline = &pv
			byID[id] = v
		}
	}
	return nil
}

// File is GET /v1/files/{id}; apperr.NotFound "file_not_found" for anything Hydrate drops.
func (s *Service) File(ctx context.Context, p auth.Principal, nodeID uuid.UUID) (FileView, error) {
	views, err := s.Hydrate(ctx, p, []uuid.UUID{nodeID})
	if err != nil {
		return FileView{}, err
	}
	if len(views) == 0 {
		return FileView{}, fileNotFound()
	}
	return views[0], nil
}

// SetMediaKind is where the listing filters read media kind (contract §4.5). When the value
// changes it appends node_updated for the version's node in the same transaction, so the index
// (P06), which only follows the change log, sees it; setting the value the version already has
// logs nothing. An unknown version is apperr.NotFound "version_not_found".
func (s *Service) SetMediaKind(ctx context.Context, versionID uuid.UUID, kind string) error {
	if !slices.Contains(MediaKinds, kind) {
		return apperr.New(apperr.Invalid, "invalid_media_kind", "unknown media kind "+kind)
	}
	return s.setVersionField(ctx, func(q *db.Queries) (db.SetVersionMediaKindRow, error) {
		return q.SetVersionMediaKind(ctx, db.SetVersionMediaKindParams{MediaKind: kind, ID: versionID})
	})
}

// SetCategory is SetMediaKind for the category; nil clears it.
func (s *Service) SetCategory(ctx context.Context, versionID uuid.UUID, category *string) error {
	return s.setVersionField(ctx, func(q *db.Queries) (db.SetVersionMediaKindRow, error) {
		row, err := q.SetVersionCategory(ctx, db.SetVersionCategoryParams{Category: category, ID: versionID})
		return db.SetVersionMediaKindRow(row), err
	})
}

// setVersionField runs one of the two updates and logs node_updated when it changed something.
// It takes no space lock: the tree does not change, and Append orders the log by itself.
func (s *Service) setVersionField(ctx context.Context, update func(q *db.Queries) (db.SetVersionMediaKindRow, error)) error {
	return s.st.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		row, err := update(q)
		if errors.Is(err, pgx.ErrNoRows) {
			return versionNotFound()
		}
		if err != nil {
			return fmt.Errorf("files: update version: %w", err)
		}
		if !row.Changed {
			return nil
		}
		_, err = changes.Append(ctx, tx, row.SpaceID, row.NodeID, changes.NodeUpdated)
		return err
	})
}
