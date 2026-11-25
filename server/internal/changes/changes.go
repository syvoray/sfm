// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package changes is the append-only log of mutations to the file tree. Clients sync from it by
// sequence number, and every entry also becomes a node.changed event.
package changes

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/store/db"
)

// Op is what happened to a node.
type Op string

const (
	NodeCreated     Op = "node_created"
	NodeUpdated     Op = "node_updated" // rename, new current version, media kind or category (Task 11)
	NodeMoved       Op = "node_moved"
	NodeTrashed     Op = "node_trashed"
	NodeRestored    Op = "node_restored"
	NodePurged      Op = "node_purged"
	TagsChanged     Op = "tags_changed"
	FavoriteChanged Op = "favorite_changed"
	AnalysisChanged Op = "analysis_changed" // written by P05
	ChunksChanged   Op = "chunks_changed"   // written by P05
	NotesChanged    Op = "notes_changed"    // written by P05
)

// Entry is one line of the log.
type Entry struct {
	Seq     int64
	SpaceID uuid.UUID
	NodeID  uuid.UUID
	Op      Op
	At      time.Time
}

// Append must be called inside the transaction that performs the mutation.
func Append(ctx context.Context, tx pgx.Tx, spaceID, nodeID uuid.UUID, op Op) (seq int64, err error) {
	q := db.New(tx)
	if err := q.LockChanges(ctx); err != nil {
		return 0, fmt.Errorf("changes: lock: %w", err)
	}
	seq, err = q.InsertChange(ctx, db.InsertChangeParams{SpaceID: spaceID, NodeID: nodeID, Op: string(op)})
	if err != nil {
		return 0, fmt.Errorf("changes: append: %w", err)
	}
	return seq, nil
}

// AppendMany appends one entry per node, in the order given, and returns the seq of the last one
// (0 for no nodes). Same rule as Append.
func AppendMany(ctx context.Context, tx pgx.Tx, spaceID uuid.UUID, nodeIDs []uuid.UUID, op Op) (lastSeq int64, err error) {
	if len(nodeIDs) == 0 {
		return 0, nil
	}
	q := db.New(tx)
	if err := q.LockChanges(ctx); err != nil {
		return 0, fmt.Errorf("changes: lock: %w", err)
	}
	lastSeq, err = q.InsertChanges(ctx, db.InsertChangesParams{SpaceID: spaceID, Op: string(op), NodeIds: nodeIDs})
	if err != nil {
		return 0, fmt.Errorf("changes: append: %w", err)
	}
	return lastSeq, nil
}

// ReadAfter returns up to limit entries with a seq greater than afterSeq, in seq order.
func ReadAfter(ctx context.Context, q db.DBTX, afterSeq int64, limit int) ([]Entry, error) {
	rows, err := db.New(q).ReadChangesAfter(ctx, db.ReadChangesAfterParams{AfterSeq: afterSeq, PageLimit: int32(limit)})
	if err != nil {
		return nil, fmt.Errorf("changes: read: %w", err)
	}
	out := make([]Entry, 0, len(rows))
	for _, r := range rows {
		out = append(out, Entry{Seq: r.Seq, SpaceID: r.SpaceID, NodeID: r.NodeID, Op: Op(r.Op), At: r.At})
	}
	return out, nil
}

// Head returns the seq of the last entry, 0 for an empty log.
func Head(ctx context.Context, q db.DBTX) (int64, error) {
	seq, err := db.New(q).ChangesHead(ctx)
	if err != nil {
		return 0, fmt.Errorf("changes: head: %w", err)
	}
	return seq, nil
}
