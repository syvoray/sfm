// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/qdrant/go-client/qdrant"

	"github.com/syvoray/sfm/server/internal/store/db"
)

// Verify compares Postgres and Qdrant for each live, filled target, maxNodes file nodes at a time
// after the target's VerifyAfter (wrapping around at the end), and repairs what differs (spec §12.4):
//   - a file without a card row, or a point or file point missing from Qdrant: its rows are
//     dropped and the node is reconciled, so the points are written again (dense pending);
//   - a point whose payload seq is older than its row's applied_seq: the node is reconciled;
//   - a point of the node that no row knows: deleted;
//   - a row marked dense whose point has no dense vector: back to pending (ResetDense);
//   - card rows of nodes that no longer exist: the node is reconciled, which deletes it.
//
// A batch is read and repaired under the target's lock, so that nothing the syncer writes
// meanwhile is taken for a difference.
func (m *Manager) Verify(ctx context.Context, maxNodes int) error {
	targets, err := m.catalog.List(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, t := range targets {
		if t.State == StateRetiring || !t.Filled {
			continue
		}
		work, err := m.verifyTarget(ctx, t.ID, maxNodes)
		if err != nil {
			errs = append(errs, fmt.Errorf("index: verify generation %d: %w", t.Generation, err))
			continue
		}
		if work {
			m.enqueueBackfill(t.ID)
		}
	}
	return errors.Join(errs...)
}

// verifyTarget checks and repairs one batch of one target.
func (m *Manager) verifyTarget(ctx context.Context, targetID uuid.UUID, maxNodes int) (work bool, err error) {
	err = WithTargetLock(ctx, m.d.Store, targetID, func(_ pgx.Tx, q *db.Queries) error {
		rows, err := q.ListIndexTargets(ctx)
		if err != nil {
			return fmt.Errorf("index: list the targets: %w", err)
		}
		var t *Target
		for _, c := range targetsFrom(rows) {
			if c.ID == targetID && c.State != StateRetiring && c.Filled {
				t = &c
			}
		}
		if t == nil {
			return nil
		}
		ids, err := m.d.Source.FileNodesAfter(ctx, t.VerifyAfter, maxNodes)
		if err != nil {
			return err
		}
		next := uuid.Nil
		if len(ids) == maxNodes && len(ids) > 0 {
			next = ids[len(ids)-1]
		}
		redo := map[uuid.UUID]bool{}
		var order []uuid.UUID
		mark := func(n uuid.UUID) {
			if !redo[n] {
				redo[n] = true
				order = append(order, n)
			}
		}

		// Card rows of nodes that no longer exist.
		cards, err := q.ListCardNodesAfter(ctx, db.ListCardNodesAfterParams{TargetID: t.ID, After: t.VerifyAfter, MaxRows: int32(maxNodes)})
		if err != nil {
			return fmt.Errorf("index: card nodes: %w", err)
		}
		if len(cards) > 0 {
			exist, err := m.d.Source.ExistingNodes(ctx, cards)
			if err != nil {
				return err
			}
			for _, n := range cards {
				if !exist[n] {
					mark(n)
				}
			}
		}

		var dropRows, resetRows, orphans []uuid.UUID
		if len(ids) > 0 {
			pointRows, err := q.ListIndexPointsForNodes(ctx, db.ListIndexPointsForNodesParams{TargetID: t.ID, NodeIds: ids})
			if err != nil {
				return fmt.Errorf("index: rows of the batch: %w", err)
			}
			seen, err := m.scrollSeqs(ctx, t.ChunksCollection, ids, false)
			if err != nil {
				return err
			}
			var noDense map[uuid.UUID]int64
			if t.HasModel() {
				if noDense, err = m.scrollSeqs(ctx, t.ChunksCollection, ids, true); err != nil {
					return err
				}
			}
			known := map[uuid.UUID]bool{}
			cardNode := map[uuid.UUID]uuid.UUID{} // card point -> node
			for _, r := range pointRows {
				known[r.PointID] = true
				if r.Kind == "card" {
					cardNode[r.NodeID] = r.PointID
				}
				seq, ok := seen[r.PointID]
				switch {
				case !ok:
					dropRows = append(dropRows, r.PointID)
					mark(r.NodeID)
				case seq < r.AppliedSeq:
					mark(r.NodeID)
				}
				if _, lost := noDense[r.PointID]; ok && lost && r.DenseState == "done" {
					resetRows = append(resetRows, r.PointID)
				}
			}
			for _, n := range ids {
				if _, ok := cardNode[n]; !ok {
					mark(n) // never indexed
				}
			}
			for p := range seen {
				if !known[p] {
					orphans = append(orphans, p)
				}
			}
			files, err := m.filePoints(ctx, t.FilesCollection, cardNode)
			if err != nil {
				return err
			}
			for n, cardID := range cardNode {
				if !files[n] {
					dropRows = append(dropRows, cardID)
					mark(n)
				}
			}
		}

		if len(dropRows) > 0 {
			if err := q.DeleteIndexPoints(ctx, db.DeleteIndexPointsParams{TargetID: t.ID, PointIds: dropRows}); err != nil {
				return fmt.Errorf("index: drop the rows of missing points: %w", err)
			}
		}
		if err := m.writer.Delete(ctx, t.ChunksCollection, orphans); err != nil {
			return err
		}
		if len(resetRows) > 0 {
			if err := q.ResetDense(ctx, db.ResetDenseParams{TargetID: t.ID, PointIds: resetRows}); err != nil {
				return fmt.Errorf("index: reset lost dense vectors: %w", err)
			}
			work = true
		}
		for _, n := range order {
			w, err := m.syncer.Reconcile(ctx, q, *t, n, t.CursorSeq, PriorityLow)
			if err != nil {
				if !skippable(err) {
					return err
				}
				m.d.Logger.Error("index: the verifier skips a node that cannot be indexed", "node_id", n.String(),
					"target_id", t.ID.String(), "error", err.Error())
				continue
			}
			work = work || w
		}
		if len(order) > 0 || len(orphans) > 0 || len(resetRows) > 0 {
			m.d.Logger.Info("index: the verifier repaired the index", "generation", t.Generation,
				"nodes", len(order), "orphans", len(orphans), "lost_vectors", len(resetRows))
		}
		if err := q.SetIndexTargetVerifyAfter(ctx, db.SetIndexTargetVerifyAfterParams{VerifyAfter: next, ID: t.ID}); err != nil {
			return fmt.Errorf("index: record the verification: %w", err)
		}
		return nil
	})
	return work, err
}

// scrollSeqs returns the points of the nodes in a collection with their payload seq; with
// withoutDense, only those that have no dense vector.
func (m *Manager) scrollSeqs(ctx context.Context, collection string, nodes []uuid.UUID, withoutDense bool) (map[uuid.UUID]int64, error) {
	keys := make([]string, len(nodes))
	for i, n := range nodes {
		keys[i] = n.String()
	}
	filter := &qdrant.Filter{Must: []*qdrant.Condition{qdrant.NewMatchKeywords("node_id", keys...)}}
	if withoutDense {
		filter.MustNot = []*qdrant.Condition{qdrant.NewHasVector(VectorDense)}
	}
	out := map[uuid.UUID]int64{}
	var offset *qdrant.PointId
	for {
		points, next, err := m.d.Qdrant.ScrollAndOffset(ctx, &qdrant.ScrollPoints{
			CollectionName: collection, Filter: filter, Offset: offset, Limit: qdrant.PtrOf(uint32(scrollBatch)),
			WithPayload: qdrant.NewWithPayloadInclude("seq"),
		})
		if err != nil {
			return nil, fmt.Errorf("index: scroll %s: %w", collection, err)
		}
		for _, p := range points {
			if id, err := uuid.Parse(p.GetId().GetUuid()); err == nil {
				out[id] = p.GetPayload()["seq"].GetIntegerValue()
			}
		}
		if next == nil || len(points) == 0 {
			return out, nil
		}
		offset = next
	}
}

// filePoints reports which of the nodes have their file point.
func (m *Manager) filePoints(ctx context.Context, collection string, nodes map[uuid.UUID]uuid.UUID) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	if len(nodes) == 0 {
		return out, nil
	}
	ids := make([]*qdrant.PointId, 0, len(nodes))
	for n := range nodes {
		ids = append(ids, pointID(n))
	}
	points, err := m.d.Qdrant.Get(ctx, &qdrant.GetPoints{CollectionName: collection, Ids: ids})
	if err != nil {
		return nil, fmt.Errorf("index: file points: %w", err)
	}
	for _, p := range points {
		if id, err := uuid.Parse(p.GetId().GetUuid()); err == nil {
			out[id] = true
		}
	}
	return out, nil
}
