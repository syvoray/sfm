// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/lexical"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// Priorities of dense work (index_points.priority): the backfill serves higher first.
const (
	PriorityNormal   int16 = 50 // the node itself changed
	PriorityLow      int16 = 10 // folder moves, fills, reindexing
	PriorityDeferred int16 = 0  // the backfill could not embed it: tried after the rest, not counted as work
)

// SyncerDeps are what a Syncer works with.
type SyncerDeps struct {
	Store       *store.Store
	Writer      *Writer
	Source      Source
	Changes     ChangeLog
	Catalog     *Catalog
	Logger      *slog.Logger
	OnDenseWork func(targetID uuid.UUID) // after a commit that left dense work or stale cards
}

// Syncer keeps the targets in step with Postgres.
type Syncer struct{ d SyncerDeps }

// NewSyncer builds a Syncer; a nil Logger discards.
func NewSyncer(d SyncerDeps) *Syncer {
	if d.Logger == nil {
		d.Logger = slog.New(slog.DiscardHandler)
	}
	return &Syncer{d: d}
}

// desired is one chunk point the node should have.
type desired struct {
	id    uuid.UUID
	kind  string
	text  string
	hash  string
	chunk *pipeline.Chunk // nil for the card
}

// Reconcile makes target t hold the current Postgres state of one file: file point, card and
// chunks, with payload and lex vectors at once. Dense vectors are copied from the target
// t.CopyFromID when the embedded text is identical, otherwise left for the backfill (denseWork).
// A node that is gone loses its points, and so do the nodes below it. A folder is a no-op.
// Points that Qdrant lost while their rows stayed are written again (see Repair).
// q belongs to a transaction that holds the target lock.
func (s *Syncer) Reconcile(ctx context.Context, q *db.Queries, t Target, nodeID uuid.UUID, seq int64, priority int16) (denseWork bool, err error) {
	denseWork, err = s.reconcile(ctx, q, t, nodeID, seq, priority)
	if !MissingPoint(err) {
		return denseWork, err
	}
	s.d.Logger.Warn("index: Qdrant lost points of a node; they are written again", slog.String("node_id", nodeID.String()),
		slog.String("target_id", t.ID.String()), slog.String("error", err.Error()))
	return s.Repair(ctx, q, t, nodeID, seq, priority)
}

// Repair writes again the points of a node that Qdrant lost while Postgres kept their rows (an
// older Qdrant backup restored, points deleted by hand): the rows of the missing points go, the
// card row too when the file point is missing, and the node is reconciled, which writes those
// points whole, dense vector pending (or copied). q belongs to a transaction that holds the
// target lock.
func (s *Syncer) Repair(ctx context.Context, q *db.Queries, t Target, nodeID uuid.UUID, seq int64, priority int16) (denseWork bool, err error) {
	if err := s.forgetLost(ctx, q, t, nodeID); err != nil {
		return false, err
	}
	return s.reconcile(ctx, q, t, nodeID, seq, priority)
}

// forgetLost drops the rows of the node's points that Qdrant does not have, and the card row when
// the file point is missing.
func (s *Syncer) forgetLost(ctx context.Context, q *db.Queries, t Target, nodeID uuid.UUID) error {
	rows, err := q.ListIndexPointsForNode(ctx, db.ListIndexPointsForNodeParams{TargetID: t.ID, NodeID: nodeID})
	if err != nil {
		return fmt.Errorf("index: rows of node %s: %w", nodeID, err)
	}
	if len(rows) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.PointID
	}
	chunks, err := s.d.Writer.Existing(ctx, t.ChunksCollection, ids)
	if err != nil {
		return err
	}
	files, err := s.d.Writer.Existing(ctx, t.FilesCollection, []uuid.UUID{nodeID})
	if err != nil {
		return err
	}
	var lost []uuid.UUID
	for _, r := range rows {
		if !chunks[r.PointID] || (r.Kind == "card" && !files[nodeID]) {
			lost = append(lost, r.PointID)
		}
	}
	if len(lost) == 0 {
		return nil
	}
	if err := q.DeleteIndexPoints(ctx, db.DeleteIndexPointsParams{TargetID: t.ID, PointIds: lost}); err != nil {
		return fmt.Errorf("index: drop the rows of points Qdrant lost: %w", err)
	}
	return nil
}

// reconcile is Reconcile without the repair of lost points.
func (s *Syncer) reconcile(ctx context.Context, q *db.Queries, t Target, nodeID uuid.UUID, seq int64, priority int16) (denseWork bool, err error) {
	doc, err := s.d.Source.FileDoc(ctx, nodeID)
	if errors.Is(err, ErrGone) {
		return false, s.removeNode(ctx, q, t, nodeID)
	}
	if err != nil {
		return false, err
	}
	if doc.Folder {
		return false, nil
	}

	card := CardText(doc)
	cardID := CardPointID(nodeID)
	want := []desired{{id: cardID, kind: "card", text: card, hash: ContentHash(card)}}
	seen := map[uuid.UUID]bool{cardID: true}
	for i := range doc.Chunks {
		c := &doc.Chunks[i]
		if seen[c.ID] {
			continue
		}
		seen[c.ID] = true
		text := ChunkText(*c)
		want = append(want, desired{id: c.ID, kind: string(c.Kind), text: text, hash: ContentHash(text), chunk: c})
	}
	rows, err := q.ListIndexPointsForNode(ctx, db.ListIndexPointsForNodeParams{TargetID: t.ID, NodeID: nodeID})
	if err != nil {
		return false, fmt.Errorf("index: rows of node %s: %w", nodeID, err)
	}
	existing := make(map[uuid.UUID]db.ListIndexPointsForNodeRow, len(rows))
	for _, r := range rows {
		existing[r.PointID] = r
	}
	var fresh, changed []desired
	for _, w := range want {
		r, ok := existing[w.id]
		switch {
		case !ok:
			fresh = append(fresh, w)
		case r.ContentHash != w.hash:
			changed = append(changed, w)
		}
	}
	copied, err := s.copyDense(ctx, q, t, nodeID, fresh)
	if err != nil {
		return false, err
	}

	// New points, whole.
	cardIsNew := false
	var points []Point
	for _, w := range fresh {
		p := Point{ID: w.id, Dense: copied[w.id], Lex: lexical.Document(w.text)}
		if w.chunk == nil {
			p.Payload, cardIsNew = CardChunkPayload(doc, card, seq), true
		} else {
			p.Payload = ChunkPayload(doc, *w.chunk, seq)
		}
		points = append(points, p)
	}
	if err := s.d.Writer.Upsert(ctx, t.ChunksCollection, VectorDense, points); err != nil {
		return false, err
	}
	if cardIsNew {
		file := Point{ID: nodeID, Dense: copied[cardID], Lex: lexical.Document(card), Payload: FilePayload(doc, card, t.Model, seq)}
		if err := s.d.Writer.Upsert(ctx, t.FilesCollection, VectorCard, []Point{file}); err != nil {
			return false, err
		}
	}

	// Points whose text changed keep their dense vector until the backfill replaces it.
	for _, w := range changed {
		lex := lexical.Document(w.text)
		if err := s.d.Writer.SetLex(ctx, t.ChunksCollection, w.id, lex); err != nil {
			return false, err
		}
		own := map[string]any{"text": clean(card)}
		if w.chunk != nil {
			own = chunkOwn(*w.chunk)
		} else if err := s.d.Writer.SetLex(ctx, t.FilesCollection, nodeID, lex); err != nil {
			return false, err
		}
		if err := s.d.Writer.SetPayload(ctx, t.ChunksCollection, w.id, own); err != nil {
			return false, err
		}
		if err := q.UpdateIndexPointContent(ctx, db.UpdateIndexPointContentParams{
			ContentHash: w.hash, TokensEst: int32(EstimateTokens(w.text)), Priority: priority, AppliedSeq: seq,
			TargetID: t.ID, PointID: w.id,
		}); err != nil {
			return false, fmt.Errorf("index: update row %s: %w", w.id, err)
		}
	}

	// The file's fields, on every point of the node.
	if !cardIsNew {
		if err := s.d.Writer.OverwritePayload(ctx, t.FilesCollection, nodeID, FilePayload(doc, card, t.Model, seq)); err != nil {
			return false, err
		}
	}
	if err := s.d.Writer.SetPayloadByNodes(ctx, t.ChunksCollection, map[uuid.UUID]map[string]any{nodeID: ChunkFields(doc, seq)}); err != nil {
		return false, err
	}

	// Points the node no longer has.
	var stale []uuid.UUID
	for id := range existing {
		if !seen[id] {
			stale = append(stale, id)
		}
	}
	if len(stale) > 0 {
		if err := s.d.Writer.Delete(ctx, t.ChunksCollection, stale); err != nil {
			return false, err
		}
		if err := q.DeleteIndexPoints(ctx, db.DeleteIndexPointsParams{TargetID: t.ID, PointIds: stale}); err != nil {
			return false, fmt.Errorf("index: delete rows of node %s: %w", nodeID, err)
		}
	}

	// The rows.
	if len(fresh) > 0 {
		p := db.InsertIndexPointsParams{TargetID: t.ID, NodeID: nodeID, Priority: priority, AppliedSeq: seq}
		for _, w := range fresh {
			dense := ""
			if copied[w.id] != nil {
				dense = w.hash
			}
			p.PointIds = append(p.PointIds, w.id)
			p.Kinds = append(p.Kinds, w.kind)
			p.ContentHashes = append(p.ContentHashes, w.hash)
			p.DenseHashes = append(p.DenseHashes, dense)
			p.Tokens = append(p.Tokens, int32(EstimateTokens(w.text)))
		}
		if err := q.InsertIndexPoints(ctx, p); err != nil {
			return false, fmt.Errorf("index: insert rows of node %s: %w", nodeID, err)
		}
	}
	if err := q.SetIndexPointsSeq(ctx, db.SetIndexPointsSeqParams{AppliedSeq: seq, TargetID: t.ID, NodeIds: []uuid.UUID{nodeID}}); err != nil {
		return false, fmt.Errorf("index: sequence of node %s: %w", nodeID, err)
	}
	if err := q.ClearCardStale(ctx, db.ClearCardStaleParams{TargetID: t.ID, NodeID: nodeID}); err != nil {
		return false, fmt.Errorf("index: card of node %s: %w", nodeID, err)
	}

	if !t.HasModel() {
		return false, nil
	}
	work := len(changed) > 0
	for _, w := range fresh {
		work = work || copied[w.id] == nil
	}
	return work, nil
}

// copyDense reads, from the target t copies from, the dense vectors of the fresh points whose
// text is the one that target embedded. Nothing is copied into a target without a model, from a
// target that is gone, retiring or blocked by the canary check, or across models that are not the
// same.
func (s *Syncer) copyDense(ctx context.Context, q *db.Queries, t Target, nodeID uuid.UUID, fresh []desired) (map[uuid.UUID][]float32, error) {
	if !t.HasModel() || t.CopyFromID == uuid.Nil || len(fresh) == 0 {
		return nil, nil
	}
	targets, err := s.d.Catalog.List(ctx)
	if err != nil {
		return nil, err
	}
	var src *Target
	for i := range targets {
		if c := targets[i]; c.ID == t.CopyFromID && c.State != StateRetiring && c.HasModel() && !c.DenseBlocked &&
			c.Model.Family == t.Model.Family && c.Model.Dimension == t.Model.Dimension && c.Model.FormatVersion == t.Model.FormatVersion {
			src = &targets[i]
		}
	}
	if src == nil {
		return nil, nil
	}
	rows, err := q.ListIndexPointsForNode(ctx, db.ListIndexPointsForNodeParams{TargetID: src.ID, NodeID: nodeID})
	if err != nil {
		return nil, fmt.Errorf("index: rows of node %s in the source target: %w", nodeID, err)
	}
	embedded := make(map[uuid.UUID]string, len(rows))
	for _, r := range rows {
		if r.DenseHash != "" && r.DenseHash == r.ContentHash {
			embedded[r.PointID] = r.DenseHash
		}
	}
	var ids []uuid.UUID
	for _, w := range fresh {
		if embedded[w.id] == w.hash {
			ids = append(ids, w.id)
		}
	}
	if len(ids) == 0 {
		return nil, nil
	}
	return s.d.Writer.Dense(ctx, src.ChunksCollection, VectorDense, ids)
}

// removeNode deletes the points of a node that is gone, and of every node that was below it, with
// their rows.
func (s *Syncer) removeNode(ctx context.Context, q *db.Queries, t Target, nodeID uuid.UUID) error {
	gone := map[uuid.UUID]bool{nodeID: true}
	for _, coll := range []string{t.FilesCollection, t.ChunksCollection} {
		nodes, err := s.d.Writer.DeleteNode(ctx, coll, nodeID)
		if err != nil {
			return err
		}
		for _, n := range nodes {
			gone[n] = true
		}
	}
	for n := range gone {
		if err := q.DeleteIndexPointsForNode(ctx, db.DeleteIndexPointsForNodeParams{TargetID: t.ID, NodeID: n}); err != nil {
			return fmt.Errorf("index: delete rows of node %s: %w", n, err)
		}
	}
	return nil
}
