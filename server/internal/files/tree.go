// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package files

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// Update is PATCH /v1/nodes/{id}. name, parentID or both; the destination must be a live folder of
// the same space. Appends node_moved when the parent changes, node_updated for a rename alone.
// For a folder there is one entry, for the folder: consumers expand it (contract §4.6).
func (s *Service) Update(ctx context.Context, p auth.Principal, nodeID uuid.UUID, name *string, parentID *uuid.UUID) (NodeView, error) {
	n, err := s.Authorize(ctx, p, nodeID, AccessWrite)
	if err != nil {
		return NodeView{}, err
	}
	if n.ParentID == nil {
		return NodeView{}, cannotModifyRoot()
	}
	if name == nil && parentID == nil {
		return NodeView{}, apperr.New(apperr.Invalid, "nothing_to_change", "give a new name, a new parent or both")
	}
	cleaned := ""
	if name != nil {
		if cleaned, err = CleanName(*name); err != nil {
			return NodeView{}, err
		}
	}
	if parentID != nil {
		dest, err := s.Authorize(ctx, p, *parentID, AccessWrite)
		if err != nil {
			return NodeView{}, err
		}
		if dest.SpaceID != n.SpaceID {
			return NodeView{}, nodeNotFound() // moving across spaces is a copy, not a move
		}
	}
	var out NodeView
	err = s.st.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		if err := lockSpace(ctx, q, n.SpaceID); err != nil {
			return err
		}
		cur, err := liveNode(ctx, q, nodeID)
		if err != nil {
			return err
		}
		// Name and parent read under the lock: a rename alone must not undo a concurrent move,
		// nor a move alone a concurrent rename.
		newName, newParent := cur.Name, *cur.ParentID
		if name != nil {
			newName = cleaned
		}
		if parentID != nil {
			newParent = *parentID
		}
		moving := newParent != *cur.ParentID
		if moving {
			if err := liveFolder(ctx, q, newParent); err != nil {
				return err
			}
			if err := notUnder(ctx, q, newParent, nodeID, "move_into_itself", "a folder cannot move into itself"); err != nil {
				return err
			}
		}
		key := NameKey(newName)
		sibling, err := q.GetLiveChild(ctx, db.GetLiveChildParams{ParentID: &newParent, NormalizedName: key})
		if err == nil && sibling.ID != nodeID { // the node never clashes with itself: a.txt → A.txt
			return nameConflict(nil)
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("files: find sibling: %w", err)
		}
		op := changes.NodeUpdated
		if moving {
			op = changes.NodeMoved
			err = q.MoveNode(ctx, db.MoveNodeParams{ID: nodeID, ParentID: &newParent, Name: newName, NormalizedName: key})
		} else {
			err = q.RenameNode(ctx, db.RenameNodeParams{ID: nodeID, Name: newName, NormalizedName: key})
		}
		if err != nil {
			if siblingNameTaken(err) {
				return nameConflict(err)
			}
			return fmt.Errorf("files: update node: %w", err)
		}
		if out, err = readView(ctx, q, nodeID); err != nil {
			return err
		}
		_, err = changes.Append(ctx, tx, n.SpaceID, nodeID, op)
		return err
	})
	if err != nil {
		return NodeView{}, err
	}
	return out, nil
}

// Copy is POST /v1/nodes/{id}/copy. Copies a file (a new node whose version 1 shares the blob) or a
// folder with its live content. name "" keeps the source name; onConflict is "rename" (default) or
// "fail". Runs OnVersionCreated for every copied file and appends node_created for every new node.
func (s *Service) Copy(ctx context.Context, p auth.Principal, nodeID, parentID uuid.UUID, name, onConflict string) (NodeView, error) {
	policy := onConflict
	if policy == "" {
		policy = OnConflictRename
	}
	if policy != OnConflictRename && policy != OnConflictFail {
		return NodeView{}, apperr.New(apperr.Invalid, "invalid_on_conflict", "on_conflict must be rename or fail")
	}
	src, err := s.Authorize(ctx, p, nodeID, AccessRead)
	if err != nil {
		return NodeView{}, err
	}
	if src.TrashedAt != nil {
		return NodeView{}, nodeNotFound()
	}
	topName := src.Name
	if name != "" {
		topName = name
	}
	if topName, err = CleanName(topName); err != nil {
		return NodeView{}, err
	}
	dest, err := s.Authorize(ctx, p, parentID, AccessWrite)
	if err != nil {
		return NodeView{}, err
	}
	var out NodeView
	err = s.st.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		// Only the destination's tree changes; the source is read in one statement, a snapshot.
		if err := lockSpace(ctx, q, dest.SpaceID); err != nil {
			return err
		}
		if err := liveFolder(ctx, q, parentID); err != nil {
			return err
		}
		if src.Kind == KindFolder {
			if err := notUnder(ctx, q, parentID, nodeID, "copy_into_itself", "a folder cannot be copied into itself"); err != nil {
				return err
			}
		}
		rows, err := q.ListSubtree(ctx, db.ListSubtreeParams{RootID: nodeID, LiveOnly: true})
		if err != nil {
			return fmt.Errorf("files: read the source: %w", err)
		}
		if len(rows) == 0 || rows[0].ID != nodeID {
			return nodeNotFound()
		}
		if _, err := q.GetLiveChild(ctx, db.GetLiveChildParams{ParentID: &parentID, NormalizedName: NameKey(topName)}); err == nil {
			if policy == OnConflictFail {
				return nameConflict(nil)
			}
			if topName, err = freeName(ctx, q, parentID, topName); err != nil {
				return err
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("files: find sibling: %w", err)
		}
		created, err := s.copyRows(ctx, tx, q, rows, dest.SpaceID, parentID, topName, p.UserID)
		if err != nil {
			return err
		}
		if out, err = readView(ctx, q, created[0]); err != nil {
			return err
		}
		_, err = changes.AppendMany(ctx, tx, dest.SpaceID, created, changes.NodeCreated)
		return err
	})
	if err != nil {
		return NodeView{}, err
	}
	return out, nil
}

// copyRows inserts a copy of a subtree listed parents first, the top one under parentID as
// topName, and returns the new ids in the same order.
func (s *Service) copyRows(ctx context.Context, tx pgx.Tx, q *db.Queries, rows []db.ListSubtreeRow, spaceID, parentID uuid.UUID, topName string, by uuid.UUID) ([]uuid.UUID, error) {
	// The claims keep a concurrent purge of the source from deleting a shared blob. They are taken
	// up front, in hash order: two copies sharing blobs in another order cannot deadlock.
	sizes := map[string]int64{}
	for _, r := range rows {
		if NodeKind(r.Kind) == KindFile && r.BlobSha256 != nil {
			sizes[*r.BlobSha256] = *r.Size
		}
	}
	hashes := slices.Sorted(maps.Keys(sizes))
	for _, h := range hashes {
		if err := s.ClaimBlob(ctx, tx, h, sizes[h]); err != nil {
			return nil, err
		}
	}
	newIDs := make(map[uuid.UUID]uuid.UUID, len(rows))
	created := make([]uuid.UUID, 0, len(rows))
	for i, r := range rows {
		id, err := uuid.NewV7()
		if err != nil {
			return nil, fmt.Errorf("files: node id: %w", err)
		}
		parent, name := parentID, topName
		if i > 0 {
			parent, name = newIDs[*r.ParentID], r.Name // sibling names were unique already
		}
		newIDs[r.ID] = id
		created = append(created, id)
		in := db.InsertNodeParams{
			ID: id, SpaceID: spaceID, ParentID: &parent, Kind: r.Kind, Name: name, NormalizedName: NameKey(name), CreatedBy: by,
		}
		if NodeKind(r.Kind) == KindFolder || r.BlobSha256 == nil {
			if err := q.InsertNode(ctx, in); err != nil {
				return nil, insertErr(err)
			}
			continue
		}
		versionID, err := uuid.NewV7()
		if err != nil {
			return nil, fmt.Errorf("files: version id: %w", err)
		}
		in.CurrentVersionID = &versionID
		if err := q.InsertNode(ctx, in); err != nil {
			return nil, insertErr(err)
		}
		if _, _, err := s.insertVersion(ctx, tx, q, id, versionID, 1, newVersion{
			sha: *r.BlobSha256, size: *r.Size, mime: deref(r.Mime), mtime: r.ClientMtime, createdBy: by,
		}, false); err != nil {
			return nil, err
		}
	}
	return created, nil
}

// notUnder fails with code when dest is node itself or one of its descendants.
func notUnder(ctx context.Context, q *db.Queries, dest, node uuid.UUID, code, detail string) error {
	chain, err := q.ListAncestors(ctx, dest)
	if err != nil {
		return fmt.Errorf("files: ancestors: %w", err)
	}
	for _, a := range chain {
		if a.ID == node {
			return apperr.New(apperr.Invalid, code, detail)
		}
	}
	return nil
}

// liveNode reads a node that must exist outside the trash.
func liveNode(ctx context.Context, q *db.Queries, id uuid.UUID) (db.Node, error) {
	n, err := q.GetNode(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && n.TrashedAt != nil) {
		return db.Node{}, nodeNotFound()
	}
	if err != nil {
		return db.Node{}, fmt.Errorf("files: get node: %w", err)
	}
	return n, nil
}

// readView reads a node back with the size and type of its current version.
func readView(ctx context.Context, q *db.Queries, id uuid.UUID) (NodeView, error) {
	row, err := q.GetNode(ctx, id)
	if err != nil {
		return NodeView{}, fmt.Errorf("files: read node: %w", err)
	}
	return viewOf(ctx, q, nodeFrom(row))
}

func insertErr(err error) error {
	if siblingNameTaken(err) {
		return nameConflict(err)
	}
	return fmt.Errorf("files: insert node: %w", err)
}

func cannotModifyRoot() error {
	return apperr.New(apperr.Invalid, "cannot_modify_root", "the root folder of a space cannot be changed")
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}
