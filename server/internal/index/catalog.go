// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/syvoray/sfm/server/internal/store/db"
)

// viewMaxAge is how long View reuses the view it computed.
const viewMaxAge = 2 * time.Second

// Catalog reads index_targets. It is safe for concurrent use.
type Catalog struct {
	q      *db.Queries
	prefix string
	now    func() time.Time

	mu     sync.Mutex
	view   View
	viewAt time.Time
	cached bool
}

// NewCatalog uses now as its clock; nil means time.Now.
func NewCatalog(q *db.Queries, prefix string, now func() time.Time) *Catalog {
	if now == nil {
		now = time.Now
	}
	return &Catalog{q: q, prefix: prefix, now: now}
}

// List returns every target in generation order.
func (c *Catalog) List(ctx context.Context) ([]Target, error) {
	rows, err := c.q.ListIndexTargets(ctx)
	if err != nil {
		return nil, fmt.Errorf("index: list the targets: %w", err)
	}
	return targetsFrom(rows), nil
}

// targetsFrom converts the rows of ListIndexTargets.
func targetsFrom(rows []db.ListIndexTargetsRow) []Target {
	targets := make([]Target, len(rows))
	for i, r := range rows {
		targets[i] = Target{
			ID: r.ID, Generation: r.Generation, State: State(r.State), Fingerprint: r.Fingerprint,
			Model: Model{
				ID: r.EmbedModelID, Family: r.EmbedFamily, Dimension: int(r.EmbedDimension), FormatVersion: r.EmbedFormatVersion,
			},
			Quantization: r.Quantization, FilesCollection: r.FilesCollection, ChunksCollection: r.ChunksCollection,
			DenseBlocked: r.DenseBlocked, CursorSeq: r.CursorSeq, CopyFromID: r.CopyFromID,
			FillAfter: r.FillAfter, Filled: r.Filled, VerifyAfter: r.VerifyAfter,
			PointsTotal: r.PointsTotal, PointsDense: r.PointsDense, CreatedAt: r.CreatedAt, ActivatedAt: r.ActivatedAt,
		}
	}
	return targets
}

// View returns the view computed less than two seconds ago, or a new one when fresh is true.
func (c *Catalog) View(ctx context.Context, fresh bool) (View, error) {
	c.mu.Lock()
	if !fresh && c.cached && c.now().Sub(c.viewAt) < viewMaxAge {
		v := c.view
		c.mu.Unlock()
		return v, nil
	}
	c.mu.Unlock()

	targets, err := c.List(ctx)
	if err != nil {
		return View{}, err
	}
	v := View{}
	v.FilesAlias, v.ChunksAlias = Aliases(c.prefix)
	for _, t := range targets {
		switch t.State {
		case StateActive:
			v.Ready, v.Model, v.Quantized, v.Coverage = true, t.Model, t.Quantization != "none", t.Coverage()
			v.DenseBlocked = t.DenseBlocked
		case StateBuilding:
			v.Reindexing = true
		}
	}
	c.mu.Lock()
	c.view, c.viewAt, c.cached = v, c.now(), true
	c.mu.Unlock()
	return v, nil
}
