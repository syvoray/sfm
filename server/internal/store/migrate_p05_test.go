// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
	"github.com/syvoray/sfm/server/internal/testutil/ingesttest"
)

// sqlState runs one statement in a transaction and returns the Postgres error code, or "".
func sqlState(t *testing.T, st *store.Store, sql string, args ...any) string {
	t.Helper()
	ctx := context.Background()
	err := st.InTx(ctx, func(tx pgx.Tx, _ *db.Queries) error {
		_, err := tx.Exec(ctx, sql, args...)
		return err
	})
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return pe.Code
	}
	if err != nil {
		t.Fatal(err)
	}
	return ""
}

func TestP05MigrationsApplyAndEnforceShapes(t *testing.T) {
	env := ingesttest.New(t)
	node, v := env.AddFile(t, "a.txt", []byte("a"))
	id := func() uuid.UUID { u, _ := uuid.NewV7(); return u }

	cases := []struct {
		name, sql string
		args      []any
		want      string
	}{
		{"voice note needs a recording",
			`INSERT INTO notes (id, node_id, author_id, kind, transcript_status) VALUES ($1, $2, $3, 'voice', 'pending')`,
			[]any{id(), node.ID, env.UserID}, "23514"},
		{"text note has no transcript status",
			`INSERT INTO notes (id, node_id, author_id, kind, text, transcript_status) VALUES ($1, $2, $3, 'text', 'hi', 'pending')`,
			[]any{id(), node.ID, env.UserID}, "23514"},
		{"note chunk needs its note",
			`INSERT INTO chunks (id, node_id, kind, ordinal, text) VALUES ($1, $2, 'note', 0, 'x')`,
			[]any{id(), node.ID}, "23514"},
		{"content chunk needs a real version",
			`INSERT INTO chunks (id, node_id, version_id, kind, ordinal, text) VALUES ($1, $2, $3, 'content', 0, 'x')`,
			[]any{id(), node.ID, id()}, "23503"},
		{"unknown sensitivity",
			`INSERT INTO analyses (node_id, version_id, sensitivity) VALUES ($1, $2, 'secret')`,
			[]any{node.ID, v.ID}, "23514"},
		{"confidence above 1",
			`INSERT INTO analyses (node_id, version_id, confidence) VALUES ($1, $2, 1.5)`,
			[]any{node.ID, v.ID}, "23514"},
		{"valid content chunk",
			`INSERT INTO chunks (id, node_id, version_id, kind, ordinal, text, locator) VALUES ($1, $2, $3, 'content', 0, 'x', '{"page":1}')`,
			[]any{id(), node.ID, v.ID}, ""},
		{"valid voice note",
			`INSERT INTO notes (id, node_id, author_id, kind, audio_sha256, transcript_status) VALUES ($1, $2, $3, 'voice', 'abc', 'no_model')`,
			[]any{id(), node.ID, env.UserID}, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := sqlState(t, env.Store, tc.sql, tc.args...); got != tc.want {
				t.Errorf("SQLSTATE = %q, want %q", got, tc.want)
			}
		})
	}
}
