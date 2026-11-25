// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package files is the file tree: spaces, folders, files and their versions, the trash, tags and
// favorites. Every tree mutation takes the space lock and is recorded in the change log.
package files

import (
	"context"
	"errors"
	"sync"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/blob"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// Service is the file tree of every space.
type Service struct {
	st     *store.Store
	blobs  blob.Store
	signer *auth.ContentSigner

	versionHooks []func(ctx context.Context, tx pgx.Tx, n Node, v Version) error
	blobGates    []func(ctx context.Context, tx pgx.Tx, sha256 string) (bool, error)

	pipelineMu sync.RWMutex
	pipeline   PipelineLookup // nil: Hydrate leaves FileView.Pipeline nil
}

// NewService builds the file service. signer issues the content URLs of file views (Task 11).
func NewService(st *store.Store, blobs blob.Store, signer *auth.ContentSigner) *Service {
	return &Service{st: st, blobs: blobs, signer: signer}
}

func nodeFrom(n db.Node) Node {
	return Node{
		ID: n.ID, SpaceID: n.SpaceID, ParentID: n.ParentID, Kind: NodeKind(n.Kind), Name: n.Name,
		CurrentVersionID: n.CurrentVersionID, CreatedBy: n.CreatedBy,
		CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt, TrashedAt: n.TrashedAt,
	}
}

func versionFrom(v db.FileVersion) Version {
	return Version{
		ID: v.ID, NodeID: v.NodeID, VersionNo: int(v.VersionNo), BlobSHA256: v.BlobSha256,
		Size: v.Size, MIME: v.Mime, ClientMTime: v.ClientMtime, CreatedAt: v.CreatedAt,
	}
}

func nodeNotFound() error {
	return apperr.New(apperr.NotFound, "node_not_found", "no such file or folder")
}

func notAFolder() error {
	return apperr.New(apperr.Invalid, "not_a_folder", "the parent must be a folder")
}

func nameConflict(cause error) error {
	return apperr.Wrap(apperr.Conflict, "name_conflict", "the folder already has an item with this name", cause)
}

// siblingNameTaken reports whether err is the unique index on live sibling names. The space lock
// makes the check before an insert atomic; the index is the safety net behind it.
func siblingNameTaken(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "nodes_live_sibling_name"
}
