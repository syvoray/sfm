// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package files

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/store/db"
)

// ErrBlobMissing means a blob is registered but its content is gone from the store: put it again.
var ErrBlobMissing = errors.New("files: blob content is missing from the store")

// ClaimBlob, inside the caller's transaction and before it stores a reference to a blob, registers
// the blob and locks its row until the transaction ends, so that no purge deletes it meanwhile.
func (s *Service) ClaimBlob(ctx context.Context, tx pgx.Tx, sha256 string, size int64) error {
	// The row lock comes first: a release that holds it has already deleted the content, and we
	// see that below instead of pointing at a deleted file.
	if err := db.New(tx).UpsertBlob(ctx, db.UpsertBlobParams{Sha256: sha256, Size: size, StorageKey: sha256}); err != nil {
		return fmt.Errorf("files: register blob: %w", err)
	}
	stored, found, err := s.blobs.Stat(ctx, sha256)
	if err != nil {
		return fmt.Errorf("files: stat blob: %w", err)
	}
	if !found {
		return ErrBlobMissing
	}
	if stored != size {
		return fmt.Errorf("files: blob %s has %d bytes in the store, not %d", sha256, stored, size)
	}
	return nil
}

// ReleaseBlob deletes a blob when no file version references it and no BlobInUse check claims it.
// The content goes before the commit, while the row is still locked.
func (s *Service) ReleaseBlob(ctx context.Context, sha256 string) (deleted bool, err error) {
	err = s.st.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		if _, err := q.LockBlob(ctx, sha256); errors.Is(err, pgx.ErrNoRows) {
			return nil
		} else if err != nil {
			return fmt.Errorf("files: lock blob: %w", err)
		}
		referenced, err := q.BlobIsReferenced(ctx, sha256)
		if err != nil {
			return fmt.Errorf("files: blob references: %w", err)
		}
		if referenced {
			return nil
		}
		for _, inUse := range s.blobGates {
			used, err := inUse(ctx, tx, sha256)
			if err != nil {
				return fmt.Errorf("files: blob in use: %w", err)
			}
			if used {
				return nil
			}
		}
		if err := q.DeleteBlob(ctx, sha256); err != nil {
			return fmt.Errorf("files: delete blob row: %w", err)
		}
		if err := s.blobs.Delete(ctx, sha256); err != nil {
			return fmt.Errorf("files: delete blob content: %w", err)
		}
		deleted = true
		return nil
	})
	if err != nil {
		return false, err
	}
	return deleted, nil
}

// BlobInUse registers a check that ReleaseBlob runs, in its transaction and under the blob's row
// lock, before deleting a blob that no file version references. Plans that keep blob hashes in
// their own tables register one (the voice-note audio of P05; P02 part B keeps its artifacts in
// Postgres and needs none). Register checks before serving requests: the list is not guarded.
func (s *Service) BlobInUse(fn func(ctx context.Context, tx pgx.Tx, sha256 string) (bool, error)) {
	s.blobGates = append(s.blobGates, fn)
}

// RegisterBlob commits the row of a blob before its content goes into the store with nothing
// referencing it yet (an upload finishing). If what follows fails, the sweep of unreferenced
// blobs in PurgeExpired finds the content and deletes it, instead of it staying forever.
func (s *Service) RegisterBlob(ctx context.Context, sha256 string, size int64) error {
	if err := s.st.Queries().UpsertBlob(ctx, db.UpsertBlobParams{Sha256: sha256, Size: size, StorageKey: sha256}); err != nil {
		return fmt.Errorf("files: register blob: %w", err)
	}
	return nil
}
