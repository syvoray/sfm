// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package files

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// Authorize returns the node when the principal may access it, apperr.NotFound otherwise.
// Trashed nodes are returned too; each operation decides what a trashed node means for it.
func (s *Service) Authorize(ctx context.Context, p auth.Principal, nodeID uuid.UUID, need Access) (Node, error) {
	return authorize(ctx, s.st.Queries(), p, nodeID, need)
}

// authorize is Authorize on any connection, so that transactions can re-check under their lock.
func authorize(ctx context.Context, q *db.Queries, p auth.Principal, nodeID uuid.UUID, need Access) (Node, error) {
	n, err := q.GetNode(ctx, nodeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Node{}, nodeNotFound()
	}
	if err != nil {
		return Node{}, fmt.Errorf("files: get node: %w", err)
	}
	role, err := q.GetMemberRole(ctx, db.GetMemberRoleParams{SpaceID: n.SpaceID, UserID: p.UserID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Node{}, nodeNotFound() // not Forbidden: a node outside your spaces does not exist for you
	}
	if err != nil {
		return Node{}, fmt.Errorf("files: member role: %w", err)
	}
	if need == AccessWrite && role == "viewer" {
		return Node{}, nodeNotFound()
	}
	return nodeFrom(n), nil
}

// Node returns a node without checking authorization.
func (s *Service) Node(ctx context.Context, nodeID uuid.UUID) (Node, error) {
	n, err := s.st.Queries().GetNode(ctx, nodeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Node{}, nodeNotFound()
	}
	if err != nil {
		return Node{}, fmt.Errorf("files: get node: %w", err)
	}
	return nodeFrom(n), nil
}

// Location returns the display path ("/Documents/2023/contract.pdf") and the ancestor ids from
// the space root to the parent. The root's path is "/".
func (s *Service) Location(ctx context.Context, nodeID uuid.UUID) (path string, ancestors []uuid.UUID, err error) {
	chain, err := s.st.Queries().ListAncestors(ctx, nodeID)
	if err != nil {
		return "", nil, fmt.Errorf("files: ancestors: %w", err)
	}
	if len(chain) == 0 {
		return "", nil, nodeNotFound()
	}
	// chain runs from the root (which has no name) down to the node itself.
	ancestors = make([]uuid.UUID, 0, len(chain)-1)
	for _, a := range chain[:len(chain)-1] {
		ancestors = append(ancestors, a.ID)
	}
	names := make([]string, 0, len(chain)-1)
	for _, a := range chain[1:] {
		names = append(names, a.Name)
	}
	return "/" + strings.Join(names, "/"), ancestors, nil
}

// View is GET /v1/nodes/{id}: the node with its ancestors.
func (s *Service) View(ctx context.Context, p auth.Principal, nodeID uuid.UUID) (NodeView, error) {
	n, err := s.Authorize(ctx, p, nodeID, AccessRead)
	if err != nil {
		return NodeView{}, err
	}
	q := s.st.Queries()
	v, err := viewOf(ctx, q, n)
	if err != nil {
		return NodeView{}, err
	}
	chain, err := q.ListAncestors(ctx, nodeID)
	if err != nil {
		return NodeView{}, fmt.Errorf("files: ancestors: %w", err)
	}
	v.Ancestors = make([]NodeRef, 0, len(chain))
	for _, a := range chain {
		if a.ID != nodeID {
			v.Ancestors = append(v.Ancestors, NodeRef{ID: a.ID, Name: a.Name})
		}
	}
	return v, nil
}

// viewOf adds the size and type of the current version to a node.
func viewOf(ctx context.Context, q *db.Queries, n Node) (NodeView, error) {
	v := NodeView{Node: n}
	if n.Kind != KindFile || n.CurrentVersionID == nil {
		return v, nil
	}
	cur, err := q.GetCurrentVersion(ctx, n.ID)
	if err != nil {
		return NodeView{}, fmt.Errorf("files: current version: %w", err)
	}
	v.Size, v.MIME = cur.Size, cur.Mime
	return v, nil
}

// CreateFolder is POST /v1/folders.
func (s *Service) CreateFolder(ctx context.Context, p auth.Principal, parentID uuid.UUID, name string) (NodeView, error) {
	name, err := CleanName(name)
	if err != nil {
		return NodeView{}, err
	}
	parent, err := s.Authorize(ctx, p, parentID, AccessWrite)
	if err != nil {
		return NodeView{}, err
	}
	var out NodeView
	err = s.st.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		n, err := createFolderTx(ctx, tx, q, parent.SpaceID, parentID, name, p.UserID)
		out = NodeView{Node: n}
		return err
	})
	if err != nil {
		return NodeView{}, err
	}
	return out, nil
}

// EnsureFolder returns the live folder called name under parentID, creating it when absent.
func (s *Service) EnsureFolder(ctx context.Context, parentID uuid.UUID, name string, createdBy uuid.UUID) (Node, error) {
	name, err := CleanName(name)
	if err != nil {
		return Node{}, err
	}
	parent, err := s.Node(ctx, parentID)
	if err != nil {
		return Node{}, err
	}
	var out Node
	err = s.st.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		if err := lockSpace(ctx, q, parent.SpaceID); err != nil {
			return err
		}
		existing, err := q.GetLiveChild(ctx, db.GetLiveChildParams{ParentID: &parentID, NormalizedName: NameKey(name)})
		switch {
		case err == nil && NodeKind(existing.Kind) == KindFolder:
			out = nodeFrom(existing)
			return nil
		case err == nil:
			return nameConflict(nil)
		case !errors.Is(err, pgx.ErrNoRows):
			return fmt.Errorf("files: find child: %w", err)
		}
		out, err = createFolderTx(ctx, tx, q, parent.SpaceID, parentID, name, createdBy)
		return err
	})
	if err != nil {
		return Node{}, err
	}
	return out, nil
}

// createFolderTx creates a folder under a live folder of spaceID. It takes the space lock
// (again, which is free inside the same transaction) and checks the parent under it.
func createFolderTx(ctx context.Context, tx pgx.Tx, q *db.Queries, spaceID, parentID uuid.UUID, name string, createdBy uuid.UUID) (Node, error) {
	if err := lockSpace(ctx, q, spaceID); err != nil {
		return Node{}, err
	}
	if err := liveFolder(ctx, q, parentID); err != nil {
		return Node{}, err
	}
	key := NameKey(name)
	if _, err := q.GetLiveChild(ctx, db.GetLiveChildParams{ParentID: &parentID, NormalizedName: key}); err == nil {
		return Node{}, nameConflict(nil)
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return Node{}, fmt.Errorf("files: find child: %w", err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Node{}, fmt.Errorf("files: node id: %w", err)
	}
	if err := q.InsertNode(ctx, db.InsertNodeParams{
		ID: id, SpaceID: spaceID, ParentID: &parentID, Kind: string(KindFolder), Name: name, NormalizedName: key, CreatedBy: createdBy,
	}); err != nil {
		if siblingNameTaken(err) {
			return Node{}, nameConflict(err)
		}
		return Node{}, fmt.Errorf("files: insert folder: %w", err)
	}
	row, err := q.GetNode(ctx, id)
	if err != nil {
		return Node{}, fmt.Errorf("files: read folder: %w", err)
	}
	if _, err := changes.Append(ctx, tx, spaceID, id, changes.NodeCreated); err != nil {
		return Node{}, err
	}
	return nodeFrom(row), nil
}

// lockSpace takes the space's tree lock for the rest of the transaction.
func lockSpace(ctx context.Context, q *db.Queries, spaceID uuid.UUID) error {
	if _, err := q.LockSpace(ctx, spaceID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return spaceNotFound()
		}
		return fmt.Errorf("files: lock space: %w", err)
	}
	return nil
}

// liveFolder checks that id is a folder outside the trash. A trashed parent counts as missing.
func liveFolder(ctx context.Context, q *db.Queries, id uuid.UUID) error {
	n, err := q.GetNode(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nodeNotFound()
	}
	if err != nil {
		return fmt.Errorf("files: get node: %w", err)
	}
	if n.TrashedAt != nil {
		return nodeNotFound()
	}
	if NodeKind(n.Kind) != KindFolder {
		return notAFolder()
	}
	return nil
}
