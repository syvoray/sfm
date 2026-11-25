// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package files

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// Trash is DELETE /v1/nodes/{id}. The node and its live descendants go to the trash with it as their
// trash root; node_trashed for each of them. Trashing a node already in the trash changes nothing.
func (s *Service) Trash(ctx context.Context, p auth.Principal, nodeID uuid.UUID) error {
	n, err := s.Authorize(ctx, p, nodeID, AccessWrite)
	if err != nil {
		return err
	}
	if n.ParentID == nil {
		return cannotModifyRoot()
	}
	return s.st.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		if err := lockSpace(ctx, q, n.SpaceID); err != nil {
			return err
		}
		ids, err := q.TrashSubtree(ctx, &nodeID)
		if err != nil {
			return fmt.Errorf("files: trash: %w", err)
		}
		_, err = changes.AppendMany(ctx, tx, n.SpaceID, ids, changes.NodeTrashed)
		return err
	})
}

// Restore is POST /v1/nodes/{id}/restore. Only a trash root comes back, with what went with it. Never
// fails on a clash: a taken name becomes "name (n)", and a parent that is gone or still in the
// trash is replaced by the space root. node_restored for each node.
func (s *Service) Restore(ctx context.Context, p auth.Principal, nodeID uuid.UUID) (NodeView, error) {
	n, err := s.Authorize(ctx, p, nodeID, AccessWrite)
	if err != nil {
		return NodeView{}, err
	}
	var out NodeView
	err = s.st.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		if err := lockSpace(ctx, q, n.SpaceID); err != nil {
			return err
		}
		cur, err := trashRoot(ctx, q, nodeID)
		if err != nil {
			return err
		}
		dest, moved, err := restoreDestination(ctx, q, cur)
		if err != nil {
			return err
		}
		name := cur.Name
		if _, err := q.GetLiveChild(ctx, db.GetLiveChildParams{ParentID: &dest, NormalizedName: NameKey(name)}); err == nil {
			if name, err = freeName(ctx, q, dest, name); err != nil {
				return err
			}
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("files: find sibling: %w", err)
		}
		// Rename or move first: restoring under a taken name would hit the unique index.
		switch {
		case moved:
			err = q.MoveNode(ctx, db.MoveNodeParams{ID: nodeID, ParentID: &dest, Name: name, NormalizedName: NameKey(name)})
		case name != cur.Name:
			err = q.RenameNode(ctx, db.RenameNodeParams{ID: nodeID, Name: name, NormalizedName: NameKey(name)})
		}
		if err != nil {
			return fmt.Errorf("files: place restored node: %w", err)
		}
		ids, err := q.RestoreTrashRoot(ctx, &nodeID)
		if err != nil {
			return fmt.Errorf("files: restore: %w", err)
		}
		if out, err = readView(ctx, q, nodeID); err != nil {
			return err
		}
		_, err = changes.AppendMany(ctx, tx, n.SpaceID, ids, changes.NodeRestored)
		return err
	})
	if err != nil {
		return NodeView{}, err
	}
	return out, nil
}

// restoreDestination is the node's parent when it exists and is live, else the space root.
func restoreDestination(ctx context.Context, q *db.Queries, n db.Node) (dest uuid.UUID, moved bool, err error) {
	parent, err := q.GetNode(ctx, *n.ParentID)
	if err == nil && parent.TrashedAt == nil && NodeKind(parent.Kind) == KindFolder {
		return parent.ID, false, nil
	}
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, fmt.Errorf("files: get parent: %w", err)
	}
	root, err := q.GetSpaceRoot(ctx, n.SpaceID)
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("files: space root: %w", err)
	}
	return root.ID, true, nil
}

// Purge is DELETE /v1/trash/{id}. Deletes a trash root and everything below it, then releases blobs.
func (s *Service) Purge(ctx context.Context, p auth.Principal, nodeID uuid.UUID) error {
	n, err := s.Authorize(ctx, p, nodeID, AccessWrite)
	if err != nil {
		return err
	}
	var hashes []string
	err = s.st.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		if err := lockSpace(ctx, q, n.SpaceID); err != nil {
			return err
		}
		root, err := trashRoot(ctx, q, nodeID)
		if err != nil {
			return err
		}
		_, hashes, err = purgeTx(ctx, tx, q, root)
		return err
	})
	if err != nil {
		return err
	}
	return s.releaseAll(ctx, hashes)
}

// PurgeExpired permanently removes nodes trashed before cutoff, at most limit trash roots per call,
// and deletes blobs that no version references any more (also those an interrupted purge left
// behind). purged counts nodes, descendants included. P02 part B schedules it.
func (s *Service) PurgeExpired(ctx context.Context, cutoff time.Time, limit int) (purged int, err error) {
	roots, err := s.st.Queries().ListExpiredTrashRoots(ctx, db.ListExpiredTrashRootsParams{Cutoff: &cutoff, PageLimit: int32(limit)})
	if err != nil {
		return 0, fmt.Errorf("files: expired trash: %w", err)
	}
	for _, r := range roots {
		var ids []uuid.UUID
		var hashes []string
		err := s.st.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
			if err := lockSpace(ctx, q, r.SpaceID); err != nil {
				return err
			}
			root, err := q.GetNode(ctx, r.ID)
			if errors.Is(err, pgx.ErrNoRows) {
				return nil // purged meanwhile
			}
			if err != nil {
				return fmt.Errorf("files: get node: %w", err)
			}
			// Restored, or trashed again since it was listed: not this call's business.
			if root.TrashRootID == nil || *root.TrashRootID != root.ID || !root.TrashedAt.Before(cutoff) {
				return nil
			}
			ids, hashes, err = purgeTx(ctx, tx, q, root)
			return err
		})
		if err != nil {
			return purged, err
		}
		purged += len(ids)
		if err := s.releaseAll(ctx, hashes); err != nil {
			return purged, err
		}
	}
	left, err := s.st.Queries().ListUnreferencedBlobs(ctx, int32(limit))
	if err != nil {
		return purged, fmt.Errorf("files: unreferenced blobs: %w", err)
	}
	return purged, s.releaseAll(ctx, left)
}

// purgeTx deletes a trash root and every node below it, those trashed on their own before
// included (they would be orphans), and logs node_purged for each. It returns the deleted ids
// and the hashes their versions used, for the caller to release after the commit.
func purgeTx(ctx context.Context, tx pgx.Tx, q *db.Queries, root db.Node) ([]uuid.UUID, []string, error) {
	rows, err := q.ListSubtree(ctx, db.ListSubtreeParams{RootID: root.ID, LiveOnly: false})
	if err != nil {
		return nil, nil, fmt.Errorf("files: list subtree: %w", err)
	}
	ids := make([]uuid.UUID, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
	}
	hashes, err := q.ListBlobsOfNodes(ctx, ids)
	if err != nil {
		return nil, nil, fmt.Errorf("files: blobs of nodes: %w", err)
	}
	// Versions, tags and favorites go with their nodes (ON DELETE CASCADE).
	if err := q.DeleteNodes(ctx, ids); err != nil {
		return nil, nil, fmt.Errorf("files: delete nodes: %w", err)
	}
	if _, err := changes.AppendMany(ctx, tx, root.SpaceID, ids, changes.NodePurged); err != nil {
		return nil, nil, err
	}
	return ids, hashes, nil
}

// releaseAll releases each blob; one that is still referenced stays.
func (s *Service) releaseAll(ctx context.Context, hashes []string) error {
	for _, h := range hashes {
		if _, err := s.ReleaseBlob(ctx, h); err != nil {
			return err
		}
	}
	return nil
}

// trashRoot reads a node that must be a trash root: not_trashed for a live node,
// trashed_with_parent for one that went to the trash with an ancestor.
func trashRoot(ctx context.Context, q *db.Queries, id uuid.UUID) (db.Node, error) {
	n, err := q.GetNode(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Node{}, nodeNotFound()
	}
	if err != nil {
		return db.Node{}, fmt.Errorf("files: get node: %w", err)
	}
	if n.TrashedAt == nil {
		return db.Node{}, apperr.New(apperr.Conflict, "not_trashed", "the item is not in the trash")
	}
	if n.TrashRootID == nil || *n.TrashRootID != n.ID {
		return db.Node{}, apperr.New(apperr.Conflict, "trashed_with_parent", "the item went to the trash with its folder: restore or purge the folder")
	}
	return n, nil
}
