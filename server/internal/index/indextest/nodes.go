// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package indextest

import (
	"context"
	"net/url"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

// NodeTable stands in for P02's nodes and file_versions tables: tables with only the columns the
// index reads (nodes: id, space_id, parent_id, kind, name, trashed_at; file_versions: id, node_id,
// media_kind, category) in schema p06_standin of a migrated database.
// Queries() runs with search_path p06_standin,public, so index_nodes.sql and search.sql run
// unchanged against rows the test controls.
type NodeTable struct{ pool *pgxpool.Pool }

// NewNodeTable creates the stand-in tables in a new database.
func NewNodeTable(t testing.TB) *NodeTable {
	t.Helper()
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)
	if _, err := store.Migrate(ctx, dsn); err != nil {
		t.Fatalf("indextest: migrate: %v", err)
	}
	conn, err := pgx.Connect(ctx, dsn)
	if err != nil {
		t.Fatalf("indextest: connect: %v", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	for _, stmt := range []string{
		`CREATE SCHEMA p06_standin`,
		`CREATE TABLE p06_standin.nodes (id uuid PRIMARY KEY, space_id uuid NOT NULL, parent_id uuid,
			kind text NOT NULL, name text NOT NULL, trashed_at timestamptz)`,
		`CREATE TABLE p06_standin.file_versions (id uuid PRIMARY KEY, node_id uuid NOT NULL, media_kind text, category text)`,
	} {
		if _, err := conn.Exec(ctx, stmt); err != nil {
			t.Fatalf("indextest: %s: %v", stmt, err)
		}
	}
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatalf("indextest: DSN: %v", err)
	}
	q := u.Query()
	q.Set("search_path", "p06_standin,public") // pgx sends unknown URL parameters as session parameters
	u.RawQuery = q.Encode()
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatalf("indextest: pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return &NodeTable{pool: pool}
}

// Queries reads and writes the stand-in tables (and the real ones of every other name).
func (n *NodeTable) Queries() *db.Queries { return db.New(n.pool) }

// Folder adds a folder; parent uuid.Nil makes a space root.
func (n *NodeTable) Folder(t testing.TB, space, parent uuid.UUID, name string) uuid.UUID {
	t.Helper()
	return n.insert(t, space, parent, "folder", name)
}

// File adds a file.
func (n *NodeTable) File(t testing.TB, space, parent uuid.UUID, name string) uuid.UUID {
	t.Helper()
	return n.insert(t, space, parent, "file", name)
}

// insert adds a node with a UUIDv7, so ids grow in the order of creation.
func (n *NodeTable) insert(t testing.TB, space, parent uuid.UUID, kind, name string) uuid.UUID {
	t.Helper()
	id := uuid.Must(uuid.NewV7())
	var p *uuid.UUID
	if parent != uuid.Nil {
		p = &parent
	}
	if _, err := n.pool.Exec(context.Background(),
		`INSERT INTO nodes (id, space_id, parent_id, kind, name) VALUES ($1, $2, $3, $4, $5)`, id, space, p, kind, name); err != nil {
		t.Fatalf("indextest: insert %s %q: %v", kind, name, err)
	}
	return id
}

// Trash puts a node in the trash.
func (n *NodeTable) Trash(t testing.TB, id uuid.UUID) {
	t.Helper()
	if _, err := n.pool.Exec(context.Background(), `UPDATE nodes SET trashed_at = now() WHERE id = $1`, id); err != nil {
		t.Fatalf("indextest: trash %s: %v", id, err)
	}
}

// Labels stores the media kind and category of a version ("" stores NULL).
func (n *NodeTable) Labels(t testing.TB, versionID, nodeID uuid.UUID, mediaKind, category string) {
	t.Helper()
	if _, err := n.pool.Exec(context.Background(), `INSERT INTO file_versions (id, node_id, media_kind, category)
		VALUES ($1, $2, NULLIF($3, ''), NULLIF($4, ''))
		ON CONFLICT (id) DO UPDATE SET node_id = EXCLUDED.node_id, media_kind = EXCLUDED.media_kind, category = EXCLUDED.category`,
		versionID, nodeID, mediaKind, category); err != nil {
		t.Fatalf("indextest: labels of %s: %v", versionID, err)
	}
}
