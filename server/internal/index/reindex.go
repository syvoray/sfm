// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// retireBatch is how many index_points rows a retirement deletes per transaction.
const retireBatch = 10000

// idleRecount is how often Maintain counts the points of a target that has no work and is not
// being built: counting reads all of its rows.
const idleRecount = 10 * time.Minute

// ReindexOptions describe a reindex.
type ReindexOptions struct {
	// Quantization of the new target: scalar, binary or none; "" keeps the active target's
	// (scalar when there is none).
	Quantization string `json:"quantization,omitempty"`
}

func reindexRunning() error {
	return apperr.New(apperr.Conflict, "reindex_running", "the index is being rebuilt already")
}

// validate refuses an unknown quantization.
func (o ReindexOptions) validate() error {
	switch o.Quantization {
	case "", "scalar", "binary", "none":
		return nil
	}
	return apperr.New(apperr.Invalid, "invalid_quantization", "the quantization is scalar, binary or none")
}

// RequestReindex records a request that the next Maintain of a worker carries out. It never talks
// to Qdrant and never fails because of the state of the index; "sfm admin reindex" uses it. A
// request that finds a rebuild in progress (a building target the canary check did not block, or
// an active target not yet filled) is satisfied by it and dropped.
func RequestReindex(ctx context.Context, q *db.Queries, o ReindexOptions) error {
	if err := o.validate(); err != nil {
		return err
	}
	doc, err := json.Marshal(o)
	if err != nil {
		return fmt.Errorf("index: encode the reindex request: %w", err)
	}
	if err := q.PutReindexRequest(ctx, doc); err != nil {
		return fmt.Errorf("index: record the reindex request: %w", err)
	}
	return nil
}

// RequestReindex is RequestReindex after checking that no target is being built
// (apperr.Conflict "reindex_running"). A building target the canary check blocked can never
// finish: it does not count, and the reindex replaces it.
func (m *Manager) RequestReindex(ctx context.Context, o ReindexOptions) error {
	targets, err := m.catalog.List(ctx)
	if err != nil {
		return err
	}
	if _, building := split(targets); building != nil && !building.DenseBlocked {
		return reindexRunning()
	}
	return RequestReindex(ctx, m.d.Store.Queries(), o)
}

// split finds the active and the building target.
func split(targets []Target) (active, building *Target) {
	for i := range targets {
		switch targets[i].State {
		case StateActive:
			active = &targets[i]
		case StateBuilding:
			building = &targets[i]
		}
	}
	return active, building
}

// sameModel reports two models whose vectors are comparable: same family, dimension and format.
func sameModel(a, b Model) bool {
	return a.ID != uuid.Nil && b.ID != uuid.Nil && a.Family == b.Family && a.Dimension == b.Dimension && a.FormatVersion == b.FormatVersion
}

// StartReindex creates a building target for the bound embedding model (sparse-only without one).
// It copies dense vectors from the active target when both have the same family, dimension and
// format and the active target is not blocked. Its cursor starts at the head of the change log and
// JobReindex fills it. apperr.Conflict "reindex_running" when a target is already being built,
// unless the canary check blocked it: that one can never finish, and the new target replaces it.
// When the active target's collections are gone (a backup restored into an empty Qdrant), the new
// target replaces it at once: it is created active, the aliases point at it, it copies nothing
// and it fills like the first target.
func (m *Manager) StartReindex(ctx context.Context, o ReindexOptions) (Target, error) {
	if err := o.validate(); err != nil {
		return Target{}, err
	}
	targets, err := m.catalog.List(ctx)
	if err != nil {
		return Target{}, err
	}
	active, building := split(targets)
	if building != nil && !building.DenseBlocked {
		return Target{}, reindexRunning()
	}
	lost := false
	if active != nil {
		exists, err := m.collectionsExist(ctx, *active)
		if err != nil {
			return Target{}, err
		}
		lost = !exists
	}
	model := m.boundModel(ctx)
	var created Target
	err = WithTargetLock(ctx, m.d.Store, uuid.Nil, func(tx pgx.Tx, q *db.Queries) error {
		rows, err := q.ListIndexTargets(ctx)
		if err != nil {
			return fmt.Errorf("index: list the targets: %w", err)
		}
		now := targetsFrom(rows)
		active, building := split(now)
		if building != nil {
			if !building.DenseBlocked {
				return reindexRunning()
			}
			if err := q.SetIndexTargetState(ctx, db.SetIndexTargetStateParams{State: string(StateRetiring), ID: building.ID}); err != nil {
				return fmt.Errorf("index: abandon generation %d: %w", building.Generation, err)
			}
			m.d.Logger.Info("index: a rebuild the canary check blocked is replaced", "generation", building.Generation)
		}
		quantization := o.Quantization
		if quantization == "" {
			quantization = defaultQuantized
			if active != nil {
				quantization = active.Quantization
			}
		}
		copyFrom := uuid.Nil
		if active != nil && !lost && !active.DenseBlocked && sameModel(active.Model, model) {
			copyFrom = active.ID
		}
		created, err = m.createTarget(ctx, tx, q, StateBuilding, quantization, copyFrom, model)
		if err != nil {
			return err
		}
		if lost && active != nil {
			return m.promote(ctx, q, active, &created)
		}
		return nil
	})
	if err != nil {
		return Target{}, err
	}
	return created, nil
}

// promote makes b the active target in place of a (nil when there is none): the aliases first,
// then, in the caller's transaction, a retiring and b active, in that order (the partial unique
// index takes one active target). A process that stops between the two leaves it for the next
// Maintain, which does the same again.
func (m *Manager) promote(ctx context.Context, q *db.Queries, a, b *Target) error {
	if err := m.writer.PointAliases(ctx, m.c.Prefix, *b); err != nil {
		return err
	}
	if a != nil {
		if err := q.SetIndexTargetState(ctx, db.SetIndexTargetStateParams{State: string(StateRetiring), ID: a.ID}); err != nil {
			return fmt.Errorf("index: retire generation %d: %w", a.Generation, err)
		}
		a.State = StateRetiring
	}
	if err := q.SetIndexTargetState(ctx, db.SetIndexTargetStateParams{State: string(StateActive), ID: b.ID}); err != nil {
		return fmt.Errorf("index: activate generation %d: %w", b.Generation, err)
	}
	b.State = StateActive
	m.d.Logger.Info("index: the aliases point at a new generation", "generation", b.Generation)
	return nil
}

// collectionsExist reports whether both collections of t exist. An error means Qdrant could not
// tell: nothing may be concluded from it.
func (m *Manager) collectionsExist(ctx context.Context, t Target) (bool, error) {
	for _, name := range []string{t.FilesCollection, t.ChunksCollection} {
		ok, err := m.d.Qdrant.CollectionExists(ctx, name)
		if err != nil {
			return false, fmt.Errorf("index: does collection %s exist: %w", name, err)
		}
		if !ok {
			return false, nil
		}
	}
	return true, nil
}

// Maintain is one maintenance tick, in this order: EnsureActive when there is no active target;
// repair lost targets (a building target whose
// collections are gone is retired; an active one is replaced at once by the building target when
// that one still has its collections, or by a new target); carry out a reindex request; run a
// pending canary check; start a reindex when a bound embedding model has another fingerprint than
// the active target (abandoning a building target of a third fingerprint); switch the aliases to
// the building target once its fill is done, its cursor reached the active one's and it has no
// dense work nor stale card left (no dense condition for a sparse-only target); delete retiring
// targets (collections, rows); refresh coverage (of a target with no work and not being built,
// every idleRecount only); publish index.progress; enqueue JobReindex and JobBackfill where work
// is left. A collection is gone only when Qdrant answers that it does not
// exist; an error from Qdrant ends the tick with nothing changed.
func (m *Manager) Maintain(ctx context.Context) error {
	targets, err := m.catalog.List(ctx)
	if err != nil {
		return err
	}
	if active, _ := split(targets); active == nil {
		if _, err := m.EnsureActive(ctx); err != nil {
			return err
		}
	}
	if err := m.repairLost(ctx); err != nil {
		return err
	}
	if err := m.takeRequest(ctx); err != nil {
		return err
	}
	if m.canaryDue.Swap(false) {
		if err := m.CheckCanary(ctx); err != nil {
			m.canaryDue.Store(true) // the next tick tries again
			m.d.Logger.Warn("index: the canary check waits", "error", err.Error())
		}
	}
	if err := m.followModel(ctx); err != nil {
		return err
	}
	if err := m.swapWhenReady(ctx); err != nil {
		return err
	}
	if err := m.deleteRetiring(ctx); err != nil {
		return err
	}
	targets, err = m.catalog.List(ctx)
	if err != nil {
		return err
	}
	work, err := m.workOf(ctx, targets)
	if err != nil {
		return err
	}
	q := m.d.Store.Queries()
	for _, t := range m.countDue(targets, work) {
		if _, err := q.RefreshIndexTargetStats(ctx, t.ID); err != nil {
			return fmt.Errorf("index: refresh generation %d: %w", t.Generation, err)
		}
	}
	targets, err = m.catalog.List(ctx)
	if err != nil {
		return err
	}
	m.publishProgress(targets, work)
	m.enqueueWork(ctx, targets, work)
	return nil
}

// repairLost retires a building target whose collections are gone and replaces a lost active
// target at once: by the building target when it still has its collections, or by a new one.
func (m *Manager) repairLost(ctx context.Context) error {
	targets, err := m.catalog.List(ctx)
	if err != nil {
		return err
	}
	lost := map[uuid.UUID]bool{}
	for _, t := range targets {
		if t.State == StateRetiring {
			continue
		}
		exists, err := m.collectionsExist(ctx, t)
		if err != nil {
			return err
		}
		if !exists {
			lost[t.ID] = true
		}
	}
	if len(lost) == 0 {
		return nil
	}
	model := m.boundModel(ctx)
	return WithTargetLock(ctx, m.d.Store, uuid.Nil, func(tx pgx.Tx, q *db.Queries) error {
		rows, err := q.ListIndexTargets(ctx)
		if err != nil {
			return fmt.Errorf("index: list the targets: %w", err)
		}
		active, building := split(targetsFrom(rows))
		if building != nil && lost[building.ID] {
			if err := q.SetIndexTargetState(ctx, db.SetIndexTargetStateParams{State: string(StateRetiring), ID: building.ID}); err != nil {
				return fmt.Errorf("index: retire generation %d: %w", building.Generation, err)
			}
			m.d.Logger.Warn("index: a target being built lost its collections and is abandoned", "generation", building.Generation)
			building = nil
		}
		if active == nil || !lost[active.ID] {
			return nil
		}
		m.d.Logger.Warn("index: the active target lost its collections; it is replaced at once", "generation", active.Generation)
		if building != nil {
			return m.promote(ctx, q, active, building)
		}
		fresh, err := m.createTarget(ctx, tx, q, StateBuilding, active.Quantization, uuid.Nil, model)
		if err != nil {
			return err
		}
		return m.promote(ctx, q, active, &fresh)
	})
}

// takeRequest carries out a reindex request, or drops it when a rebuild is in progress (not one
// the canary check blocked, which the reindex replaces). A request that cannot be carried out now
// (Qdrant down) is put back.
func (m *Manager) takeRequest(ctx context.Context) error {
	q := m.d.Store.Queries()
	raws, err := q.TakeReindexRequest(ctx)
	if err != nil {
		return fmt.Errorf("index: take the reindex request: %w", err)
	}
	if len(raws) == 0 {
		return nil
	}
	var o ReindexOptions
	if err := json.Unmarshal(raws[0], &o); err != nil {
		m.d.Logger.Warn("index: an unreadable reindex request is dropped", "error", err.Error())
		return nil
	}
	targets, err := m.catalog.List(ctx)
	if err != nil {
		return err
	}
	if active, building := split(targets); (building != nil && !building.DenseBlocked) || (active != nil && !active.Filled) {
		m.d.Logger.Info("index: a reindex request is satisfied by the rebuild in progress")
		return nil
	}
	if _, err := m.StartReindex(ctx, o); err != nil {
		var ae *apperr.Error
		if errors.As(err, &ae) && ae.Code == "reindex_running" {
			return nil
		}
		if perr := q.PutReindexRequest(ctx, raws[0]); perr != nil {
			m.d.Logger.Error("index: the reindex request is lost", "error", perr.Error())
		}
		return err
	}
	return nil
}

// followModel starts a reindex when the bound embedding model has another fingerprint than the
// active target. A building target of another fingerprint than the bound model's is abandoned
// first. Without a bound model nothing changes: the dense vectors stay usable.
func (m *Manager) followModel(ctx context.Context) error {
	em, ok := m.d.AI.EmbedModel(ctx)
	if !ok {
		return nil
	}
	fp := Fingerprint(m.targetModel(em))
	targets, err := m.catalog.List(ctx)
	if err != nil {
		return err
	}
	active, building := split(targets)
	if active == nil {
		return nil
	}
	if building != nil && building.Fingerprint != fp && building.Fingerprint != active.Fingerprint {
		if err := m.d.Store.Queries().SetIndexTargetState(ctx, db.SetIndexTargetStateParams{State: string(StateRetiring), ID: building.ID}); err != nil {
			return fmt.Errorf("index: abandon generation %d: %w", building.Generation, err)
		}
		m.d.Logger.Info("index: a rebuild for a model no longer bound is abandoned", "generation", building.Generation)
		building = nil
	}
	if active.Fingerprint == fp || building != nil {
		return nil
	}
	_, err = m.StartReindex(ctx, ReindexOptions{})
	var ae *apperr.Error
	if errors.As(err, &ae) && ae.Code == "reindex_running" {
		return nil
	}
	return err
}

// swapWhenReady switches the aliases to the building target once its fill is done, its cursor
// reached the active target's and it has no dense work (but deferred points) nor stale card left.
func (m *Manager) swapWhenReady(ctx context.Context) error {
	return WithTargetLock(ctx, m.d.Store, uuid.Nil, func(_ pgx.Tx, q *db.Queries) error {
		rows, err := q.ListIndexTargets(ctx)
		if err != nil {
			return fmt.Errorf("index: list the targets: %w", err)
		}
		active, building := split(targetsFrom(rows))
		if building == nil || !building.Filled || (active != nil && building.CursorSeq < active.CursorSeq) {
			return nil
		}
		n, err := q.CountIndexWork(ctx, db.CountIndexWorkParams{TargetID: building.ID, Deferred: PriorityDeferred})
		if err != nil {
			return fmt.Errorf("index: work of generation %d: %w", building.Generation, err)
		}
		if n.StaleCards > 0 || (building.HasModel() && n.DenseWork > 0) {
			return nil
		}
		return m.promote(ctx, q, active, building)
	})
}

// deleteRetiring deletes the retiring targets: their collections, then their rows in batches,
// then the target.
func (m *Manager) deleteRetiring(ctx context.Context) error {
	targets, err := m.catalog.List(ctx)
	if err != nil {
		return err
	}
	for _, t := range targets {
		if t.State != StateRetiring {
			continue
		}
		if err := m.writer.DropCollections(ctx, t); err != nil {
			return err
		}
		for {
			var deleted int64
			err := WithTargetLock(ctx, m.d.Store, t.ID, func(_ pgx.Tx, q *db.Queries) error {
				var err error
				deleted, err = q.DeleteIndexPointsBatch(ctx, db.DeleteIndexPointsBatchParams{TargetID: t.ID, MaxRows: retireBatch})
				return err
			})
			if err != nil {
				return fmt.Errorf("index: delete the rows of generation %d: %w", t.Generation, err)
			}
			if deleted == 0 {
				break
			}
		}
		if err := m.d.Store.Queries().DeleteIndexTarget(ctx, t.ID); err != nil {
			return fmt.Errorf("index: delete generation %d: %w", t.Generation, err)
		}
		m.d.Logger.Info("index: retired generation deleted", "generation", t.Generation)
	}
	return nil
}

// targetWork is what is left to do on a target.
type targetWork struct {
	dense, stale int64
}

// pending reports dense work that can be done now (a model, not blocked) or stale cards.
func (w targetWork) pending(t Target) bool {
	return w.stale > 0 || (t.HasModel() && !t.DenseBlocked && w.dense > 0)
}

// workOf counts the dense work (deferred points aside) and stale cards of every live target.
func (m *Manager) workOf(ctx context.Context, targets []Target) (map[uuid.UUID]targetWork, error) {
	out := map[uuid.UUID]targetWork{}
	q := m.d.Store.Queries()
	for _, t := range targets {
		if t.State == StateRetiring {
			continue
		}
		n, err := q.CountIndexWork(ctx, db.CountIndexWorkParams{TargetID: t.ID, Deferred: PriorityDeferred})
		if err != nil {
			return nil, fmt.Errorf("index: work of generation %d: %w", t.Generation, err)
		}
		out[t.ID] = targetWork{dense: n.DenseWork, stale: n.StaleCards}
	}
	return out, nil
}

// countDue returns the live targets whose points Maintain counts now: those being built or with
// work, and the others every idleRecount.
func (m *Manager) countDue(targets []Target, work map[uuid.UUID]targetWork) []Target {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	seen := make(map[uuid.UUID]time.Time, len(targets))
	var due []Target
	for _, t := range targets {
		if t.State == StateRetiring {
			continue
		}
		last, ok := m.countedAt[t.ID]
		w := work[t.ID]
		if ok && t.State != StateBuilding && w.dense == 0 && w.stale == 0 && now.Sub(last) < idleRecount {
			seen[t.ID] = last
			continue
		}
		seen[t.ID] = now
		due = append(due, t)
	}
	m.countedAt = seen // forgets the targets that are gone
	return due
}

// enqueueWork enqueues JobReindex for every live target not yet filled and JobBackfill for every
// live target with work it can do now.
func (m *Manager) enqueueWork(ctx context.Context, targets []Target, work map[uuid.UUID]targetWork) {
	for _, t := range targets {
		if t.State == StateRetiring {
			continue
		}
		if !t.Filled {
			m.enqueue(ctx, JobReindex, t.ID, jobs.PriorityBackfill, time.Time{})
		}
		if work[t.ID].pending(t) && !DenseDeferred(t, targets) {
			m.enqueue(ctx, JobBackfill, t.ID, jobs.PriorityNormal, time.Time{})
		}
	}
}
