// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// EmbedFallbackTokens is the input budget when the embedding model's limit is unknown.
const EmbedFallbackTokens = 8000

// Batch sizes of the backfill.
const (
	staleCardBatch = 64 // stale cards rebuilt per run
	embedBatch     = 32 // texts per call to AI.Embed
)

// EmbedInput is the part of text that is sent to an embedding model whose input limit is
// maxTokens (0 when unknown). It uses the budget of P05's chunker: at most
// 3*max(pipeline.MinChunkTokens, maxTokens-pipeline.EmbedMarginTokens) bytes, or
// 3*EmbedFallbackTokens bytes when maxTokens is 0, cut back to a rune boundary. A chunk made for
// the bound model comes out whole; one made for a model that accepted more tokens is cut instead
// of failing the batch (P05, "Pendências de interface" 6).
func EmbedInput(text string, maxTokens int) string {
	limit := 3 * EmbedFallbackTokens
	if maxTokens > 0 {
		limit = 3 * max(pipeline.MinChunkTokens, maxTokens-pipeline.EmbedMarginTokens)
	}
	if len(text) <= limit {
		return text
	}
	n := limit
	for n > 0 && !utf8.RuneStart(text[n]) {
		n--
	}
	return text[:n]
}

// AI is what the index needs from the AI layer. *ai.Service satisfies it.
type AI interface {
	EmbedModel(ctx context.Context) (ai.EmbedModel, bool)
	Embed(ctx context.Context, model uuid.UUID, kind ai.EmbedKind, texts []string, background bool) ([][]float32, error)
	Limits(role ai.Role) (ai.Limits, bool)
	Subscribe(fn func(ai.RoleStatus))
}

// ModelOf converts the AI layer's description of a model.
func ModelOf(m ai.EmbedModel) Model {
	return Model{ID: m.ID, Family: m.Family, Dimension: m.Dimension, FormatVersion: m.FormatVersion}
}

// DenseDeferred reports whether the active target t must not get dense vectors now: a target is
// being built with another model (it does not copy from t), so new content waits for it instead of
// being paid for twice (spec §12.4).
func DenseDeferred(t Target, all []Target) bool {
	if t.State != StateActive {
		return false
	}
	for _, o := range all {
		if o.State == StateBuilding && o.CopyFromID != t.ID {
			return true
		}
	}
	return false
}

// BackfillDeps are what a Backfill works with.
type BackfillDeps struct {
	Store   *store.Store
	Writer  *Writer
	Source  Source
	Syncer  *Syncer
	Catalog *Catalog
	AI      AI
	Logger  *slog.Logger
}

// Backfill computes the dense vectors the syncer leaves for later and rebuilds stale cards.
type Backfill struct{ d BackfillDeps }

// NewBackfill builds a Backfill; a nil Logger discards.
func NewBackfill(d BackfillDeps) *Backfill {
	if d.Logger == nil {
		d.Logger = slog.New(slog.DiscardHandler)
	}
	return &Backfill{d: d}
}

// RunOnce works on one target until no work is left or budget has passed (always at least one
// batch): it rebuilds stale cards with Reconcile at PriorityLow, then embeds the points whose dense
// vector is missing or outdated, highest priority first, 32 texts per call to AI.Embed (background
// work). A vector is written only if its text is still the one that was embedded. A point it
// cannot embed now (its file cannot be read, or its text changed and the syncer has not caught up)
// gets PriorityDeferred: it is tried again after the rest, and it is not work that keeps RunOnce
// going. Retiring, sparse-only, blocked (DenseBlocked) and deferred targets get no embedding. It
// refreshes the target's coverage before returning. err is the embedding error when the model
// failed.
func (b *Backfill) RunOnce(ctx context.Context, targetID uuid.UUID, budget time.Duration) (more bool, err error) {
	all, err := b.d.Catalog.List(ctx)
	if err != nil {
		return false, err
	}
	var t *Target
	for i := range all {
		if all[i].ID == targetID {
			t = &all[i]
		}
	}
	if t == nil || t.State == StateRetiring {
		return false, nil
	}
	if err := b.rebuildStaleCards(ctx, *t); err != nil {
		b.refresh(ctx, t.ID)
		return true, err
	}
	if !t.HasModel() || t.DenseBlocked || DenseDeferred(*t, all) {
		b.refresh(ctx, t.ID)
		return b.left(ctx, t.ID, false)
	}
	deadline := time.Now().Add(budget)
	deferred := map[uuid.UUID]bool{} // points this run put behind the rest
	for first := true; first || time.Now().Before(deadline); first = false {
		progress, err := b.embedBatch(ctx, *t, deferred)
		if err != nil {
			b.refresh(ctx, t.ID)
			return true, err
		}
		if !progress {
			break
		}
	}
	b.refresh(ctx, t.ID)
	return b.left(ctx, t.ID, true)
}

// rebuildStaleCards reconciles the nodes whose card a folder change made stale. A node that cannot
// be indexed leaves the list (the next change of it, or the verifier, brings it back) instead of
// being tried by every run.
func (b *Backfill) rebuildStaleCards(ctx context.Context, t Target) error {
	nodes, err := b.d.Store.Queries().ListStaleCards(ctx, db.ListStaleCardsParams{TargetID: t.ID, MaxRows: staleCardBatch})
	if err != nil {
		return fmt.Errorf("index: stale cards: %w", err)
	}
	for _, node := range nodes {
		err := WithTargetLock(ctx, b.d.Store, t.ID, func(_ pgx.Tx, q *db.Queries) error {
			_, err := b.d.Syncer.Reconcile(ctx, q, t, node, t.CursorSeq, PriorityLow)
			return err
		})
		if err == nil {
			continue
		}
		if !skippable(err) {
			return err
		}
		b.d.Logger.Error("index: the card of a node that cannot be indexed is left stale", slog.String("node_id", node.String()),
			slog.String("target_id", t.ID.String()), slog.String("error", err.Error()))
		if err := b.d.Store.Queries().ClearCardStale(ctx, db.ClearCardStaleParams{TargetID: t.ID, NodeID: node}); err != nil {
			return fmt.Errorf("index: card of node %s: %w", node, err)
		}
	}
	return nil
}

// work is one point to embed.
type work struct {
	row  db.ListDenseWorkRow
	text string
}

// embedBatch embeds one batch of dense work and puts the rows it cannot embed now behind the rest
// (PriorityDeferred), recording them in deferred. progress is false when the batch held nothing
// new: no work left, or only rows this run already put back.
func (b *Backfill) embedBatch(ctx context.Context, t Target, deferred map[uuid.UUID]bool) (progress bool, err error) {
	rows, err := b.d.Store.Queries().ListDenseWork(ctx, db.ListDenseWorkParams{TargetID: t.ID, MaxRows: embedBatch})
	if err != nil {
		return false, fmt.Errorf("index: dense work: %w", err)
	}
	if len(rows) == 0 {
		return false, nil
	}
	items, skipped, err := b.texts(ctx, rows)
	if err != nil {
		return false, err
	}
	var later []db.ListDenseWorkRow
	for _, r := range skipped {
		if !deferred[r.PointID] {
			deferred[r.PointID] = true
			later = append(later, r)
		}
	}
	if err := b.postpone(ctx, t, later); err != nil {
		return false, err
	}
	if len(items) == 0 {
		return len(later) > 0, nil
	}
	limits, _ := b.d.AI.Limits(ai.RoleEmbed)
	inputs := make([]string, len(items))
	for i, it := range items {
		inputs[i] = EmbedInput(it.text, limits.EmbedMaxInputTokens)
	}
	vectors, err := b.d.AI.Embed(ctx, t.Model.ID, ai.EmbedDocument, inputs, true)
	if err != nil {
		return false, err
	}
	if len(vectors) != len(items) {
		return false, fmt.Errorf("index: %d vectors for %d texts", len(vectors), len(items))
	}
	vecs := make(map[uuid.UUID][]float32, len(items))
	for i, it := range items {
		vecs[it.row.PointID] = Reduce(vectors[i], t.Model.Dimension)
	}
	err = WithTargetLock(ctx, b.d.Store, t.ID, func(_ pgx.Tx, q *db.Queries) error {
		// A point Qdrant lost while its row stayed would fail the whole batch: its file is
		// written again first, and then every vector whose text is unchanged is stored.
		if err := b.repairLost(ctx, q, t, items); err != nil {
			return err
		}
		return b.store(ctx, q, t, items, vecs)
	})
	if err != nil {
		return false, err
	}
	return true, nil
}

// store marks the items whose text is still the one that was embedded and writes their vectors:
// the chunk point's, and the card's on the file point too.
func (b *Backfill) store(ctx context.Context, q *db.Queries, t Target, items []work, vecs map[uuid.UUID][]float32) error {
	if len(items) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(items))
	hashes := make([]string, len(items))
	byID := make(map[uuid.UUID]work, len(items))
	for i, it := range items {
		ids[i], hashes[i], byID[it.row.PointID] = it.row.PointID, it.row.ContentHash, it
	}
	done, err := q.MarkDenseDone(ctx, db.MarkDenseDoneParams{TargetID: t.ID, PointIds: ids, ContentHashes: hashes})
	if err != nil {
		return fmt.Errorf("index: mark dense vectors: %w", err)
	}
	chunkVectors := make(map[uuid.UUID][]float32, len(done))
	cardVectors := map[uuid.UUID][]float32{}
	for _, id := range done {
		chunkVectors[id] = vecs[id]
		if it := byID[id]; it.row.Kind == "card" {
			cardVectors[it.row.NodeID] = vecs[id]
		}
	}
	if err := b.d.Writer.SetDense(ctx, t.ChunksCollection, VectorDense, chunkVectors); err != nil {
		return err
	}
	return b.d.Writer.SetDense(ctx, t.FilesCollection, VectorCard, cardVectors)
}

// repairLost repairs (Syncer.Repair) the nodes of the items whose point Qdrant does not have, or
// whose file point it does not have for a card. The repaired rows keep their content hash, so
// the vectors just computed for them are stored with the others. q holds the target's lock.
func (b *Backfill) repairLost(ctx context.Context, q *db.Queries, t Target, items []work) error {
	ids := make([]uuid.UUID, 0, len(items))
	var cards []uuid.UUID
	for _, it := range items {
		ids = append(ids, it.row.PointID)
		if it.row.Kind == "card" {
			cards = append(cards, it.row.NodeID)
		}
	}
	chunks, err := b.d.Writer.Existing(ctx, t.ChunksCollection, ids)
	if err != nil {
		return err
	}
	files, err := b.d.Writer.Existing(ctx, t.FilesCollection, cards)
	if err != nil {
		return err
	}
	lost := map[uuid.UUID]bool{}
	var nodes []uuid.UUID
	for _, it := range items {
		if n := it.row.NodeID; !lost[n] && (!chunks[it.row.PointID] || (it.row.Kind == "card" && !files[n])) {
			lost[n] = true
			nodes = append(nodes, n)
		}
	}
	if len(nodes) == 0 {
		return nil
	}
	cur, ok, err := lockedTarget(ctx, q, t.ID)
	if err != nil || !ok {
		return err
	}
	for _, n := range nodes {
		if _, err := b.d.Syncer.Repair(ctx, q, cur, n, cur.CursorSeq, PriorityLow); err != nil {
			if !skippable(err) {
				return err
			}
			b.d.Logger.Error("index: a node whose points Qdrant lost cannot be indexed", slog.String("node_id", n.String()),
				slog.String("target_id", t.ID.String()), slog.String("error", err.Error()))
		}
	}
	b.d.Logger.Warn("index: Qdrant lost points of some files; they are written again", slog.String("target_id", t.ID.String()),
		slog.Int("files", len(nodes)))
	return nil
}

// postpone gives rows PriorityDeferred, unless their text changed since they were listed.
func (b *Backfill) postpone(ctx context.Context, t Target, rows []db.ListDenseWorkRow) error {
	if len(rows) == 0 {
		return nil
	}
	p := db.DeferDenseWorkParams{Priority: PriorityDeferred, TargetID: t.ID}
	for _, r := range rows {
		p.PointIds, p.ContentHashes = append(p.PointIds, r.PointID), append(p.ContentHashes, r.ContentHash)
	}
	return WithTargetLock(ctx, b.d.Store, t.ID, func(_ pgx.Tx, q *db.Queries) error {
		if err := q.DeferDenseWork(ctx, p); err != nil {
			return fmt.Errorf("index: defer dense work: %w", err)
		}
		return nil
	})
}

// texts reads the current text of each row. skipped are the rows it cannot embed now: the text
// changed (the syncer has not caught up, or skipped the change), the node or chunk is gone, or the
// node cannot be read.
func (b *Backfill) texts(ctx context.Context, rows []db.ListDenseWorkRow) (items []work, skipped []db.ListDenseWorkRow, err error) {
	var chunkIDs []uuid.UUID
	for _, r := range rows {
		if r.Kind != "card" {
			chunkIDs = append(chunkIDs, r.PointID)
		}
	}
	chunks := map[uuid.UUID]pipeline.Chunk{}
	if len(chunkIDs) > 0 {
		found, err := b.d.Source.ChunksByIDs(ctx, chunkIDs)
		if err != nil {
			return nil, nil, err
		}
		for _, c := range found {
			chunks[c.ID] = c
		}
	}
	for _, r := range rows {
		var text string
		if r.Kind == "card" {
			doc, err := b.d.Source.FileDoc(ctx, r.NodeID)
			switch {
			case errors.Is(err, ErrGone):
				skipped = append(skipped, r)
				continue
			case err != nil && skippable(err):
				b.d.Logger.Warn("index: a card that cannot be read is not embedded", slog.String("node_id", r.NodeID.String()),
					slog.String("error", err.Error()))
				skipped = append(skipped, r)
				continue
			case err != nil:
				return nil, nil, err
			}
			text = CardText(doc)
		} else {
			c, ok := chunks[r.PointID]
			if !ok {
				skipped = append(skipped, r)
				continue
			}
			text = ChunkText(c)
		}
		if ContentHash(text) != r.ContentHash {
			skipped = append(skipped, r)
			continue
		}
		items = append(items, work{row: r, text: text})
	}
	return items, skipped, nil
}

// refresh recomputes the target's point counts; a failure is only logged.
func (b *Backfill) refresh(ctx context.Context, targetID uuid.UUID) {
	if _, err := b.d.Store.Queries().RefreshIndexTargetStats(ctx, targetID); err != nil {
		b.d.Logger.Warn("index: refreshing the coverage failed", slog.String("target_id", targetID.String()),
			slog.String("error", err.Error()))
	}
}

// left reports whether stale cards, or (dense) dense work that is not deferred, remain.
func (b *Backfill) left(ctx context.Context, targetID uuid.UUID, dense bool) (bool, error) {
	n, err := b.d.Store.Queries().CountIndexWork(ctx, db.CountIndexWorkParams{TargetID: targetID, Deferred: PriorityDeferred})
	if err != nil {
		return false, fmt.Errorf("index: work left: %w", err)
	}
	return n.StaleCards > 0 || (dense && n.DenseWork > 0), nil
}
