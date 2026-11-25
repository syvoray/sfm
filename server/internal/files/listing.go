// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package files

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// Sort orders of folder and file listings.
const (
	SortName   = "name"
	SortRecent = "recent"
	SortSize   = "size"
)

// MediaKinds are the values of file_versions.media_kind (contract §4.5).
var MediaKinds = []string{"document", "image", "audio", "video", "archive", "code", "data", "other"}

func checkSort(sort, def string) (string, error) {
	switch sort {
	case "":
		return def, nil
	case SortName, SortRecent, SortSize:
		return sort, nil
	}
	return "", apperr.New(apperr.Invalid, "invalid_sort", "sort must be name, recent or size")
}

// Children is GET /v1/nodes/{id}/children. Live children, folders first; sort is "name" (default),
// "recent" (newest change first) or "size" (largest first); limit 1 to 200, 0 means 50.
// Each file of the page carries its FileView in NodeView.File, from one Hydrate call for the
// whole page, so a folder listing shows what a file list needs.
func (s *Service) Children(ctx context.Context, p auth.Principal, folderID uuid.UUID, sort string, limit int, cursorText string) (Page[NodeView], error) {
	sort, err := checkSort(sort, SortName)
	if err != nil {
		return Page[NodeView]{}, err
	}
	if limit, err = pageLimit(limit); err != nil {
		return Page[NodeView]{}, err
	}
	c, hasCursor, err := decodeCursor(cursorText, "children:"+sort)
	if err != nil {
		return Page[NodeView]{}, err
	}
	folder, err := s.Authorize(ctx, p, folderID, AccessRead)
	if err != nil {
		return Page[NodeView]{}, err
	}
	if folder.TrashedAt != nil {
		return Page[NodeView]{}, nodeNotFound()
	}
	if folder.Kind != KindFolder {
		return Page[NodeView]{}, notAFolder()
	}
	rows, err := s.st.Queries().ListChildren(ctx, db.ListChildrenParams{
		ParentID: &folderID, Sort: sort, HasCursor: hasCursor,
		CursorKind: c.Kind, CursorText: c.Text, CursorNum: c.Num, CursorID: c.ID, PageLimit: int32(limit + 1),
	})
	if err != nil {
		return Page[NodeView]{}, fmt.Errorf("files: list children: %w", err)
	}
	var page Page[NodeView]
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		page.NextCursor = cursor{Order: "children:" + sort, Kind: last.KKind, Text: last.KText, Num: last.KNum, ID: last.ID}.encode()
	}
	page.Items = make([]NodeView, 0, len(rows))
	var fileIDs []uuid.UUID
	for _, r := range rows {
		page.Items = append(page.Items, NodeView{Node: nodeFrom(db.Node{
			ID: r.ID, SpaceID: r.SpaceID, ParentID: r.ParentID, Kind: r.Kind, Name: r.Name, NormalizedName: r.NormalizedName,
			CurrentVersionID: r.CurrentVersionID, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
			TrashedAt: r.TrashedAt, TrashRootID: r.TrashRootID,
		}), Size: r.Size, MIME: r.Mime})
		if NodeKind(r.Kind) == KindFile {
			fileIDs = append(fileIDs, r.ID)
		}
	}
	views, err := s.Hydrate(ctx, p, fileIDs)
	if err != nil {
		return Page[NodeView]{}, err
	}
	byID := make(map[uuid.UUID]*FileView, len(views))
	for i := range views {
		byID[views[i].ID] = &views[i]
	}
	for i := range page.Items {
		page.Items[i].File = byID[page.Items[i].ID]
	}
	return page, nil
}

// Trashed is GET /v1/trash. Trash roots of the principal's spaces, most recently trashed first.
func (s *Service) Trashed(ctx context.Context, p auth.Principal, limit int, cursorText string) (Page[NodeView], error) {
	limit, err := pageLimit(limit)
	if err != nil {
		return Page[NodeView]{}, err
	}
	c, hasCursor, err := decodeCursor(cursorText, "trash")
	if err != nil {
		return Page[NodeView]{}, err
	}
	spaces, err := s.AccessibleSpaces(ctx, p.UserID)
	if err != nil {
		return Page[NodeView]{}, err
	}
	params := db.ListTrashParams{SpaceIds: spaces, HasCursor: hasCursor, CursorID: c.ID, PageLimit: int32(limit + 1)}
	if c.At != nil {
		params.CursorAt = *c.At
	}
	rows, err := s.st.Queries().ListTrash(ctx, params)
	if err != nil {
		return Page[NodeView]{}, fmt.Errorf("files: list trash: %w", err)
	}
	var page Page[NodeView]
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		page.NextCursor = cursor{Order: "trash", At: last.TrashedAt, ID: last.ID}.encode()
	}
	page.Items = make([]NodeView, 0, len(rows))
	for _, r := range rows {
		page.Items = append(page.Items, NodeView{Node: nodeFrom(db.Node{
			ID: r.ID, SpaceID: r.SpaceID, ParentID: r.ParentID, Kind: r.Kind, Name: r.Name, NormalizedName: r.NormalizedName,
			CurrentVersionID: r.CurrentVersionID, CreatedBy: r.CreatedBy, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
			TrashedAt: r.TrashedAt, TrashRootID: r.TrashRootID,
		}), Size: r.Size, MIME: r.Mime})
	}
	return page, nil
}

// ListFilesParams filters and orders GET /v1/files.
type ListFilesParams struct {
	SpaceID       *uuid.UUID // nil: every space of the principal
	MediaKind     string     // "" for any; else document | image | audio | video | archive | code | data | other
	Category      string     // "" for any; a taxonomy key
	Tag           string     // "" for any; compared by NameKey
	FavoritesOnly bool
	Sort          string // recent (default) | name | size
	Limit         int    // 1 to 200; 0 means 50
	Cursor        string
}

// ListFiles is GET /v1/files. Live files, no AI involved.
func (s *Service) ListFiles(ctx context.Context, p auth.Principal, lp ListFilesParams) (Page[FileView], error) {
	sort, err := checkSort(lp.Sort, SortRecent)
	if err != nil {
		return Page[FileView]{}, err
	}
	limit, err := pageLimit(lp.Limit)
	if err != nil {
		return Page[FileView]{}, err
	}
	if lp.MediaKind != "" && !slices.Contains(MediaKinds, lp.MediaKind) {
		return Page[FileView]{}, apperr.New(apperr.Invalid, "invalid_media_kind", "unknown media kind")
	}
	c, hasCursor, err := decodeCursor(lp.Cursor, "files:"+sort)
	if err != nil {
		return Page[FileView]{}, err
	}
	spaces, err := s.AccessibleSpaces(ctx, p.UserID)
	if err != nil {
		return Page[FileView]{}, err
	}
	if lp.SpaceID != nil {
		if !slices.Contains(spaces, *lp.SpaceID) {
			return Page[FileView]{}, spaceNotFound()
		}
		spaces = []uuid.UUID{*lp.SpaceID}
	}
	params := db.ListFilesParams{
		SpaceIds: spaces, Sort: sort, FavoritesOnly: lp.FavoritesOnly, UserID: p.UserID,
		HasCursor: hasCursor, CursorText: c.Text, CursorNum: c.Num, CursorID: c.ID, PageLimit: int32(limit + 1),
	}
	if lp.MediaKind != "" {
		params.MediaKind = &lp.MediaKind
	}
	if lp.Category != "" {
		params.Category = &lp.Category
	}
	if lp.Tag != "" {
		key := NameKey(lp.Tag)
		params.Tag = &key
	}
	rows, err := s.st.Queries().ListFiles(ctx, params)
	if err != nil {
		return Page[FileView]{}, fmt.Errorf("files: list files: %w", err)
	}
	var page Page[FileView]
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1]
		page.NextCursor = cursor{Order: "files:" + sort, Text: last.KText, Num: last.KNum, ID: last.ID}.encode()
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	if page.Items, err = s.Hydrate(ctx, p, ids); err != nil {
		return Page[FileView]{}, err
	}
	return page, nil
}
