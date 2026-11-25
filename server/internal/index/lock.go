// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index

import (
	"context"
	"fmt"
	"hash/fnv"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// WithTargetLock runs fn in a transaction holding the target's advisory lock (key: FNV-64a of
// "sfm:index:" + id), so the syncer, the fill, the backfill and the verifier never write the
// same target at once. Embedding happens outside the lock.
func WithTargetLock(ctx context.Context, st *store.Store, targetID uuid.UUID, fn func(tx pgx.Tx, q *db.Queries) error) error {
	return st.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		if err := q.LockIndexTarget(ctx, targetLockKey(targetID)); err != nil {
			return fmt.Errorf("index: lock target %s: %w", targetID, err)
		}
		return fn(tx, q)
	})
}

// targetLockKey is the advisory lock key of a target.
func targetLockKey(id uuid.UUID) int64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte("sfm:index:" + id.String())) // writing to a hash never fails
	return int64(h.Sum64())
}

// lockedTarget reads target id again inside the transaction that holds its lock; ok is false when
// the target is gone.
func lockedTarget(ctx context.Context, q *db.Queries, id uuid.UUID) (t Target, ok bool, err error) {
	rows, err := q.ListIndexTargets(ctx)
	if err != nil {
		return Target{}, false, fmt.Errorf("index: list the targets: %w", err)
	}
	for _, c := range targetsFrom(rows) {
		if c.ID == id {
			return c, true, nil
		}
	}
	return Target{}, false, nil
}
