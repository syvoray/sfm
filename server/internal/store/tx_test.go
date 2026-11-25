// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/store/db"
)

func TestInTxCommitsOrRollsBack(t *testing.T) {
	ctx := context.Background()
	s, _ := openMigrated(t)
	put := func(q *db.Queries, key string) error {
		return q.InsertSettingIfAbsent(ctx, db.InsertSettingIfAbsentParams{Key: key, Value: []byte(`1`)})
	}
	if err := s.InTx(ctx, func(_ pgx.Tx, q *db.Queries) error { return put(q, "committed") }); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Queries().GetSetting(ctx, "committed"); err != nil {
		t.Errorf("committed row: %v", err)
	}

	boom := errors.New("boom")
	err := s.InTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		if err := put(q, "rolled-back"); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Errorf("InTx = %v, want the error of fn", err)
	}
	if _, err := s.Queries().GetSetting(ctx, "rolled-back"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("row of a failed transaction: %v, want pgx.ErrNoRows", err)
	}

	func() {
		defer func() {
			if r := recover(); r != "kaboom" {
				t.Errorf("recovered %v, want the panic to propagate", r)
			}
		}()
		_ = s.InTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
			_ = put(q, "panicked")
			panic("kaboom")
		})
	}()
	if _, err := s.Queries().GetSetting(ctx, "panicked"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("row of a panicking transaction: %v, want pgx.ErrNoRows", err)
	}
}
