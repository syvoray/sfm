// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/events"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// Estimate is what a full re-embedding of the index costs now.
type Estimate struct {
	Points int64 // points a full re-embedding computes
	Tokens int64
	Calls  int64 // embedding calls, 32 texts each
}

// TargetStatus is a target as the admin sees it.
type TargetStatus struct {
	Target
	Coverage  float64
	CursorLag int64 // head of the change log minus the target's cursor
}

// Status is the state of the index.
type Status struct {
	State           string // ready | reindexing | backfilling | unavailable
	Coverage        float64
	ReindexRequired string // "" | embed_model_changed | canary_mismatch | collections_missing
	Targets         []TargetStatus
	Estimate        Estimate
}

// statusQdrantWait bounds the one Qdrant call of Status: the admin page and the binding preview
// must not wait for a host that does not answer (one that does not resolve takes about 20 s).
const statusQdrantWait = 3 * time.Second

// Status describes the index for the admin; Estimate is what a full reindex would embed now. It
// works while Qdrant is down: the state is then unavailable.
func (m *Manager) Status(ctx context.Context) (Status, error) {
	targets, err := m.catalog.List(ctx)
	if err != nil {
		return Status{}, err
	}
	head, err := m.d.Changes.Head(ctx, m.d.Store.Pool())
	if err != nil {
		return Status{}, fmt.Errorf("index: head of the change log: %w", err)
	}
	st := Status{State: "unavailable", Targets: make([]TargetStatus, 0, len(targets))}
	for _, t := range targets {
		st.Targets = append(st.Targets, TargetStatus{Target: t, Coverage: t.Coverage(), CursorLag: max(0, head-t.CursorSeq)})
	}
	active, building := split(targets)
	if active == nil {
		return st, nil
	}
	st.Coverage = active.Coverage()
	n, err := m.d.Store.Queries().CountIndexPoints(ctx, active.ID)
	if err != nil {
		return Status{}, fmt.Errorf("index: count generation %d: %w", active.Generation, err)
	}
	st.Estimate = Estimate{Points: n.Total, Tokens: n.Tokens, Calls: (n.Total + embedBatch - 1) / embedBatch}
	qctx, cancel := context.WithTimeout(ctx, statusQdrantWait)
	exists, err := m.collectionsExist(qctx, *active)
	cancel()
	switch {
	case err != nil:
		return st, nil // Qdrant cannot be reached
	case !exists:
		st.ReindexRequired = "collections_missing"
		return st, nil
	case active.DenseBlocked || (building != nil && building.DenseBlocked):
		st.ReindexRequired = "canary_mismatch"
	default:
		if em, ok := m.d.AI.EmbedModel(ctx); ok {
			fp := Fingerprint(m.targetModel(em))
			if fp != active.Fingerprint && (building == nil || building.Fingerprint != fp) {
				st.ReindexRequired = "embed_model_changed"
			}
		}
	}
	w, err := m.d.Store.Queries().CountIndexWork(ctx, db.CountIndexWorkParams{TargetID: active.ID, Deferred: PriorityDeferred})
	if err != nil {
		return Status{}, fmt.Errorf("index: work of generation %d: %w", active.Generation, err)
	}
	work := targetWork{dense: w.DenseWork, stale: w.StaleCards}
	switch {
	case building != nil:
		st.State = "reindexing"
	case work.pending(*active):
		st.State = "backfilling"
	default:
		st.State = "ready"
	}
	return st, nil
}

// publishProgress publishes index.progress to every authenticated stream: on every tick while a
// target is being built (its dense points over its points) or the active target has work (the
// same of the active target), and once when the work is over.
func (m *Manager) publishProgress(targets []Target, work map[uuid.UUID]targetWork) {
	active, building := split(targets)
	if active == nil || m.d.Events == nil {
		return
	}
	state, of := "ready", active
	switch {
	case building != nil:
		state, of = "reindexing", building
	case work[active.ID].pending(*active):
		state = "backfilling"
	}
	m.mu.Lock()
	last := m.progress
	m.progress = state
	m.mu.Unlock()
	if state == "ready" && last == "ready" {
		return
	}
	m.d.Events.Publish(events.Event{Type: "index.progress", Data: map[string]any{
		"state": state, "coverage": of.Coverage(), "done": of.PointsDense, "total": of.PointsTotal,
	}})
}
