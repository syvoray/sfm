// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// ChangeLog is how the index reads the change log.
type ChangeLog interface {
	ReadAfter(ctx context.Context, q db.DBTX, afterSeq int64, limit int) ([]changes.Entry, error)
	Head(ctx context.Context, q db.DBTX) (int64, error)
}

// Changes is the ChangeLog of the changes package.
type Changes struct{}

func (Changes) ReadAfter(ctx context.Context, q db.DBTX, afterSeq int64, limit int) ([]changes.Entry, error) {
	return changes.ReadAfter(ctx, q, afterSeq, limit)
}

func (Changes) Head(ctx context.Context, q db.DBTX) (int64, error) { return changes.Head(ctx, q) }

// SyncOnce applies, to each target that is not retiring, the changes after its cursor, at most
// limit per target, and advances the cursor in the same transaction as the writes. A folder that
// was renamed or moved (NodeUpdated, NodeMoved) updates ancestors, path and trashed of every file
// below it at once and marks their cards stale. Trash, restore, purge and copy need no expansion:
// P02 part A appends one entry per affected node (changes.AppendMany). A node whose error will not go away by retrying (a
// document Qdrant rejects, a node whose data cannot be read) is logged and skipped; any other
// error stops that target's batch and leaves its cursor where it was. A failing target does not
// stop the others: the errors of all targets are returned joined (errors.Join).
func (s *Syncer) SyncOnce(ctx context.Context, limit int) (applied int, err error) {
	targets, err := s.d.Catalog.List(ctx)
	if err != nil {
		return 0, err
	}
	var errs []error
	for _, t := range targets {
		if t.State == StateRetiring {
			continue
		}
		n, work, err := s.syncTarget(ctx, t.ID, limit)
		if err != nil {
			errs = append(errs, fmt.Errorf("index: sync generation %d: %w", t.Generation, err))
			continue
		}
		applied += n
		if work && s.d.OnDenseWork != nil {
			s.d.OnDenseWork(t.ID)
		}
	}
	return applied, errors.Join(errs...)
}

// nodeChanges are the entries of one node in a batch.
type nodeChanges struct {
	id     uuid.UUID
	seq    int64 // the latest
	folder bool  // renamed or moved: it may be a folder whose files need their location
}

// syncTarget applies one batch to one target under its lock. The target is read again under the
// lock: another process may have moved its cursor, or retired it, since the catalog was listed.
func (s *Syncer) syncTarget(ctx context.Context, targetID uuid.UUID, limit int) (applied int, work bool, err error) {
	err = WithTargetLock(ctx, s.d.Store, targetID, func(tx pgx.Tx, q *db.Queries) error {
		rows, err := q.ListIndexTargets(ctx)
		if err != nil {
			return fmt.Errorf("index: list the targets: %w", err)
		}
		var t *Target
		for _, c := range targetsFrom(rows) {
			if c.ID == targetID && c.State != StateRetiring {
				t = &c
			}
		}
		if t == nil {
			return nil
		}
		entries, err := s.d.Changes.ReadAfter(ctx, tx, t.CursorSeq, limit)
		if err != nil {
			return fmt.Errorf("index: read the change log: %w", err)
		}
		if len(entries) == 0 {
			return nil
		}
		var order []*nodeChanges
		byNode := map[uuid.UUID]*nodeChanges{}
		for _, e := range entries {
			n := byNode[e.NodeID]
			if n == nil {
				n = &nodeChanges{id: e.NodeID}
				byNode[e.NodeID] = n
				order = append(order, n)
			}
			n.seq = max(n.seq, e.Seq)
			n.folder = n.folder || e.Op == changes.NodeUpdated || e.Op == changes.NodeMoved
		}
		for _, n := range order {
			w, err := s.apply(ctx, q, *t, n)
			if err != nil {
				if !skippable(err) {
					return err
				}
				s.d.Logger.Error("index: a node that cannot be indexed is skipped", slog.String("node_id", n.id.String()),
					slog.String("target_id", t.ID.String()), slog.String("error", err.Error()))
				continue
			}
			work = work || w
		}
		last := entries[len(entries)-1].Seq
		if err := q.AdvanceIndexTargetCursor(ctx, db.AdvanceIndexTargetCursorParams{CursorSeq: last, ID: t.ID}); err != nil {
			return fmt.Errorf("index: advance the cursor: %w", err)
		}
		applied = len(entries)
		return nil
	})
	if err != nil {
		return 0, false, err
	}
	return applied, work, nil
}

// apply brings one node of a batch into the target: a folder that was renamed or moved updates
// the files below it; anything else is reconciled.
func (s *Syncer) apply(ctx context.Context, q *db.Queries, t Target, n *nodeChanges) (bool, error) {
	if n.folder {
		doc, err := s.d.Source.FileDoc(ctx, n.id)
		if err == nil && doc.Folder {
			return s.expandFolder(ctx, q, t, doc, n.seq)
		}
	}
	return s.Reconcile(ctx, q, t, n.id, n.seq, PriorityNormal)
}

// expandFolder gives every file below folder f its new ancestors, path and trash state at once,
// and marks their cards stale: the backfill rebuilds them at low priority.
func (s *Syncer) expandFolder(ctx context.Context, q *db.Queries, t Target, f FileDoc, seq int64) (bool, error) {
	below, err := s.d.Source.Subtree(ctx, f.NodeID)
	if err != nil {
		return false, err
	}
	if len(below) == 0 {
		return false, nil
	}
	fields := make(map[uuid.UUID]map[string]any, len(below))
	ids := make([]uuid.UUID, 0, len(below))
	for _, sf := range below {
		ancestors := append(append(uuidStrings(f.Ancestors), f.NodeID.String()), uuidStrings(sf.RelIDs)...)
		fields[sf.NodeID] = map[string]any{
			"ancestors": ancestors, "path": clean(f.Path + "/" + strings.Join(sf.RelNames, "/")),
			"trashed": f.Trashed || sf.Trashed, "seq": seq,
		}
		ids = append(ids, sf.NodeID)
	}
	for _, coll := range []string{t.FilesCollection, t.ChunksCollection} {
		if err := s.d.Writer.SetPayloadByNodes(ctx, coll, fields); err != nil {
			return false, err
		}
	}
	if err := q.MarkCardsStale(ctx, db.MarkCardsStaleParams{TargetID: t.ID, NodeIds: ids}); err != nil {
		return false, fmt.Errorf("index: mark the cards below %s: %w", f.NodeID, err)
	}
	if err := q.SetIndexPointsSeq(ctx, db.SetIndexPointsSeqParams{AppliedSeq: seq, TargetID: t.ID, NodeIds: ids}); err != nil {
		return false, fmt.Errorf("index: sequence of the files below %s: %w", f.NodeID, err)
	}
	return true, nil
}

// skippable reports an error that retrying will not cure: the node's data cannot be read or
// assembled, Qdrant refuses its document, or a point is still missing after Repair. Context,
// database and connection errors, and the other gRPC codes (Qdrant down, a missing collection),
// are not.
func skippable(err error) bool {
	var pe *pgconn.PgError
	var ce *pgconn.ConnectError
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return false
	case errors.As(err, &pe), errors.As(err, &ce), pgconn.Timeout(err):
		return false
	case MissingPoint(err):
		return true
	}
	if st, ok := status.FromError(err); ok { // a gRPC status, wrapped or not
		switch st.Code() {
		case codes.InvalidArgument, codes.FailedPrecondition, codes.OutOfRange:
			return true
		}
		return false
	}
	return true
}
