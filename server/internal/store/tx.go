// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package store

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syvoray/sfm/server/internal/store/db"
)

// Pool exposes the connection pool: for LISTEN connections and for reads outside a transaction.
func (s *Store) Pool() *pgxpool.Pool { return s.pool }

// InTx runs fn in a transaction: commit when fn returns nil, rollback otherwise (and on panic,
// which then propagates). The error of fn is returned as it is.
func (s *Store) InTx(ctx context.Context, fn func(tx pgx.Tx, q *db.Queries) error) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}
	committed := false
	defer func() {
		if !committed {
			// A failed rollback closes the connection, which also ends the transaction.
			_ = tx.Rollback(ctx)
		}
	}()
	if err := fn(tx, db.New(tx)); err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("store: commit: %w", err)
	}
	committed = true
	return nil
}
