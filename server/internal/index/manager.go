// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/qdrant/go-client/qdrant"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/events"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/lexical"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
)

const (
	JobBackfill = "index_backfill" // payload {"target_id": "..."}; one per target (UniqueKey = target id)
	JobReindex  = "reindex"        // payload {"target_id": "..."}; fills a target from Postgres (Task 13)
)

// Timings of the jobs and loops.
const (
	jobBudget        = 45 * time.Second // work per job run before it enqueues itself again
	syncTickBudget   = 10 * time.Second // an index_sync tick stops after this
	syncBatch        = 500              // changes per target per SyncOnce
	fillBatch        = 200              // files per fill step
	verifyBatch      = 500              // files per target per verification
	healthCheckWait  = 5 * time.Second
	enqueueWait      = 10 * time.Second
	cleanupWait      = 10 * time.Second
	reachWait        = 2 * time.Second  // a reachability check of Qdrant waits this long
	downBackoff      = 10 * time.Second // the loops stay off a Qdrant that did not answer this long
	backfillRequeue  = time.Second
	defaultQuantized = "scalar"
)

// jobOptions are the options of JobBackfill and JobReindex.
var jobOptions = jobs.KindOptions{Concurrency: 1, Timeout: 2 * time.Minute, MaxAttempts: 10}

// Publisher is the part of *events.Hub the index uses.
type Publisher interface{ Publish(e events.Event) }

// Queue is the part of *jobs.Queue the index uses.
type Queue interface {
	Register(kind string, h jobs.Handler, opts jobs.KindOptions)
	Enqueue(ctx context.Context, p jobs.EnqueueParams) (uuid.UUID, error)
	Every(name string, interval time.Duration, fn func(ctx context.Context) error)
}

// Deps are what the index works with.
type Deps struct {
	Store   *store.Store
	Qdrant  *qdrant.Client
	AI      AI
	Source  Source
	Changes ChangeLog
	Events  Publisher
	Logger  *slog.Logger
}

// Config is the index's configuration.
type Config struct {
	Prefix          string // SFM_QDRANT_PREFIX
	EmbedDimensions int    // SFM_EMBED_DIMENSIONS
}

// Manager owns the targets: it creates them, checks their model, runs the jobs and loops that keep
// them in step, and reports their state.
type Manager struct {
	d        Deps
	c        Config
	catalog  *Catalog
	writer   *Writer
	syncer   *Syncer
	backfill *Backfill

	mu        sync.Mutex
	queue     Queue                   // set by Start; nil means nothing is enqueued
	lastEmbed *ai.RoleStatus          // the last embed role status the subscription saw
	progress  string                  // the state of the last index.progress event
	countedAt map[uuid.UUID]time.Time // when Maintain last counted each target's points

	canaryDue atomic.Bool // a change of the embed role asks for a canary check

	gateMu    sync.Mutex
	downUntil time.Time // the loops stay off Qdrant until then (zero: Qdrant answered last time)
}

// NewManager builds the manager and the parts it shares (catalog, writer, syncer, backfill).
func NewManager(d Deps, c Config) *Manager {
	if d.Logger == nil {
		d.Logger = slog.New(slog.DiscardHandler)
	}
	if d.Changes == nil {
		d.Changes = Changes{}
	}
	m := &Manager{d: d, c: c}
	m.catalog = NewCatalog(d.Store.Queries(), c.Prefix, nil)
	m.writer = NewWriter(d.Qdrant)
	m.syncer = NewSyncer(SyncerDeps{
		Store: d.Store, Writer: m.writer, Source: d.Source, Changes: d.Changes, Catalog: m.catalog,
		Logger: d.Logger, OnDenseWork: m.enqueueBackfill,
	})
	m.backfill = NewBackfill(BackfillDeps{
		Store: d.Store, Writer: m.writer, Source: d.Source, Syncer: m.syncer, Catalog: m.catalog, AI: d.AI, Logger: d.Logger,
	})
	return m
}

func (m *Manager) Catalog() *Catalog   { return m.catalog }
func (m *Manager) Syncer() *Syncer     { return m.syncer }
func (m *Manager) Backfill() *Backfill { return m.backfill }

// targetModel is the model a new target gets for the bound embedding model: its dimension per
// TargetDimension.
func (m *Manager) targetModel(em ai.EmbedModel) Model {
	model := ModelOf(em)
	model.Dimension = TargetDimension(em, m.c.EmbedDimensions)
	return model
}

// boundModel is the target model of the bound embedding model, or Model{} (sparse-only) without one.
func (m *Manager) boundModel(ctx context.Context) Model {
	em, ok := m.d.AI.EmbedModel(ctx)
	if !ok {
		return Model{}
	}
	return m.targetModel(em)
}

// createTarget inserts a target for model in state, with its cursor at the head of the change log
// and copying from copyFrom, and creates its collections; a failure leaves neither behind. Its
// canary vectors are stored when the model answers now (CheckCanary stores them later otherwise).
// q belongs to a transaction.
func (m *Manager) createTarget(ctx context.Context, tx pgx.Tx, q *db.Queries, state State, quantization string, copyFrom uuid.UUID, model Model) (Target, error) {
	gen, err := q.NextIndexTargetGeneration(ctx)
	if err != nil {
		return Target{}, fmt.Errorf("index: next generation: %w", err)
	}
	head, err := m.d.Changes.Head(ctx, tx)
	if err != nil {
		return Target{}, fmt.Errorf("index: head of the change log: %w", err)
	}
	canary := []byte(`[]`)
	if model.ID != uuid.Nil {
		if vectors, err := m.canaryVectors(ctx, model.ID, model.Dimension); err == nil {
			canary, _ = json.Marshal(vectors)
		} else {
			m.d.Logger.Warn("index: the canary vectors wait for the embedding model", "error", err.Error())
		}
	}
	fp := Fingerprint(model)
	files, chunks := CollectionNames(m.c.Prefix, fp, gen)
	t := Target{
		ID: uuid.Must(uuid.NewV7()), Generation: gen, State: state, Fingerprint: fp, Model: model, Quantization: quantization,
		FilesCollection: files, ChunksCollection: chunks, CursorSeq: head, CopyFromID: copyFrom,
	}
	if err := q.InsertIndexTarget(ctx, db.InsertIndexTargetParams{
		ID: t.ID, Generation: gen, State: string(state), Fingerprint: fp,
		SchemaVersion: SchemaVersion, TokenizerVersion: lexical.Version,
		EmbedModelID: model.ID, EmbedFamily: model.Family, EmbedDimension: int32(model.Dimension), EmbedFormatVersion: model.FormatVersion,
		Quantization: quantization, FilesCollection: files, ChunksCollection: chunks, Canary: canary,
		CursorSeq: head, CopyFromID: copyFrom,
	}); err != nil {
		return Target{}, fmt.Errorf("index: insert generation %d: %w", gen, err)
	}
	if err := m.writer.CreateCollections(ctx, t); err != nil {
		// Bounded, and stopped with the process: a Qdrant that cannot be reached would hold it.
		cctx, cancel := context.WithTimeout(ctx, cleanupWait)
		defer cancel()
		if derr := m.writer.DropCollections(cctx, t); derr != nil {
			m.d.Logger.Warn("index: dropping the collections of a target that failed", "generation", gen, "error", derr.Error())
		}
		return Target{}, err // the transaction takes the row back
	}
	m.d.Logger.Info("index: target created", "generation", gen, "state", string(state), "model", model.Family, "dimension", model.Dimension)
	return t, nil
}

// EnsureActive returns the active target, creating the first one when there is none: with the
// bound embedding model (dimension per TargetDimension), or sparse-only when no model is bound.
// The aliases point at it at once and the reindex job fills it from Postgres (Start and every
// maintenance tick enqueue it for a target not yet filled).
func (m *Manager) EnsureActive(ctx context.Context) (Target, error) {
	var active Target
	err := WithTargetLock(ctx, m.d.Store, uuid.Nil, func(tx pgx.Tx, q *db.Queries) error {
		rows, err := q.ListIndexTargets(ctx)
		if err != nil {
			return fmt.Errorf("index: list the targets: %w", err)
		}
		for _, t := range targetsFrom(rows) {
			if t.State == StateActive {
				active = t
				return nil
			}
		}
		active, err = m.createTarget(ctx, tx, q, StateActive, defaultQuantized, uuid.Nil, m.boundModel(ctx))
		return err
	})
	if err != nil {
		return Target{}, err
	}
	// Pointed every time: a process that stopped between the creation and this call left the
	// aliases behind.
	if err := m.writer.PointAliases(ctx, m.c.Prefix, active); err != nil {
		return active, err
	}
	return active, nil
}

// targetPayload is the payload of JobBackfill and JobReindex.
type targetPayload struct {
	TargetID uuid.UUID `json:"target_id"`
}

// enqueue adds a job for a target, unique per target; without a queue (Start not called) nothing.
func (m *Manager) enqueue(ctx context.Context, kind string, targetID uuid.UUID, priority int, runAt time.Time) {
	m.mu.Lock()
	q := m.queue
	m.mu.Unlock()
	if q == nil {
		return
	}
	ectx, cancel := context.WithTimeout(context.WithoutCancel(ctx), enqueueWait)
	defer cancel()
	if _, err := q.Enqueue(ectx, jobs.EnqueueParams{
		Kind: kind, Payload: targetPayload{TargetID: targetID}, Priority: priority, RunAt: runAt, UniqueKey: targetID.String(),
	}); err != nil {
		m.d.Logger.Warn("index: enqueueing a job failed", "kind", kind, "target_id", targetID.String(), "error", err.Error())
	}
}

// enqueueBackfill is the syncer's OnDenseWork.
func (m *Manager) enqueueBackfill(targetID uuid.UUID) {
	m.enqueue(context.Background(), JobBackfill, targetID, jobs.PriorityNormal, time.Time{})
}

// Start ensures the active target, checks the canary, logs the Qdrant server version, registers the
// jobs JobBackfill and JobReindex and the loops "index_sync" (1 s), "index_maintain" (10 s) and
// "index_verify" (10 min) on q, enqueues JobReindex for every live target not yet filled, and
// subscribes to the AI layer so that a change in the embed role (model, connection, or the model
// coming back) schedules a canary check in the next maintenance tick (Task 13). When Qdrant or the
// model cannot be reached, Start logs a warning and still registers everything: each maintenance
// tick retries, so a worker may start before Qdrant does. Start fails only when Postgres does.
func (m *Manager) Start(ctx context.Context, q Queue) error {
	m.mu.Lock()
	m.queue = q
	m.mu.Unlock()

	// A Qdrant that does not answer within 5 s leaves the active target and the canary check to the
	// maintenance loop: every call to it could take as long again (an unresolvable name fails after
	// about 20 s), and the worker must not wait for it to start.
	hctx, cancel := context.WithTimeout(ctx, healthCheckWait)
	hc, err := m.d.Qdrant.HealthCheck(hctx)
	cancel()
	if err != nil {
		m.d.Logger.Warn("index: Qdrant cannot be reached; the index waits for it", "error", err.Error())
		m.canaryDue.Store(true)
		m.markDown()
	} else {
		m.d.Logger.Info("index: Qdrant", "version", hc.GetVersion())
		if _, err := m.EnsureActive(ctx); err != nil {
			if fromPostgres(err) {
				return err
			}
			m.d.Logger.Warn("index: the active target waits", "error", err.Error())
		}
		if err := m.CheckCanary(ctx); err != nil {
			if fromPostgres(err) {
				return err
			}
			m.d.Logger.Warn("index: the canary check waits", "error", err.Error())
			m.canaryDue.Store(true)
		}
	}

	q.Register(JobBackfill, m.handleBackfill, jobOptions)
	q.Register(JobReindex, m.handleReindex, jobOptions)
	q.Every("index_sync", time.Second, m.syncTick)
	q.Every("index_maintain", 10*time.Second, m.maintainTick)
	q.Every("index_verify", 10*time.Minute, m.verifyTick)

	targets, err := m.catalog.List(ctx)
	if err != nil {
		return err
	}
	for _, t := range targets {
		if t.State != StateRetiring && !t.Filled {
			m.enqueue(ctx, JobReindex, t.ID, jobs.PriorityBackfill, time.Time{})
		}
	}
	m.d.AI.Subscribe(m.embedChanged)
	return nil
}

// embedChanged is the subscription to the AI layer: a change of the embed role's model, provider
// or availability since the last notice asks for a canary check.
func (m *Manager) embedChanged(st ai.RoleStatus) {
	if st.Role != ai.RoleEmbed {
		return
	}
	m.mu.Lock()
	last := m.lastEmbed
	m.lastEmbed = &st
	m.mu.Unlock()
	if last == nil || last.Model != st.Model || last.Provider != st.Provider || last.Available != st.Available || last.Bound != st.Bound {
		m.canaryDue.Store(true)
	}
}

// The queue runs its periodic tasks one at a time, so a loop must not hold it on a Qdrant that
// does not answer: every call can take about 20 s to fail (an unresolvable name). After a
// connection error the loops skip their ticks for downBackoff; then a short health check decides.

// gated runs one tick of a loop unless Qdrant is known to be down, and notes a connection error.
func (m *Manager) gated(ctx context.Context, tick func(context.Context) error) error {
	if !m.qdrantUp(ctx) {
		return nil
	}
	err := tick(ctx)
	if unreachable(err) {
		m.markDown()
		m.d.Logger.Warn("index: Qdrant cannot be reached; the index loops wait for it", "error", err.Error())
	}
	return err
}

// qdrantUp reports whether a loop may talk to Qdrant now.
func (m *Manager) qdrantUp(ctx context.Context) bool {
	m.gateMu.Lock()
	until := m.downUntil
	m.gateMu.Unlock()
	if until.IsZero() {
		return true
	}
	if time.Now().Before(until) {
		return false
	}
	hctx, cancel := context.WithTimeout(ctx, reachWait)
	_, err := m.d.Qdrant.HealthCheck(hctx)
	cancel()
	if err != nil {
		m.markDown()
		return false
	}
	m.gateMu.Lock()
	m.downUntil = time.Time{}
	m.gateMu.Unlock()
	m.d.Logger.Info("index: Qdrant answers again")
	return true
}

// markDown keeps the loops off Qdrant for downBackoff.
func (m *Manager) markDown() {
	m.gateMu.Lock()
	m.downUntil = time.Now().Add(downBackoff)
	m.gateMu.Unlock()
}

// unreachable reports an error of reaching Qdrant at all.
func unreachable(err error) bool {
	if err == nil {
		return false
	}
	switch status.Code(err) {
	case codes.Unavailable, codes.DeadlineExceeded:
		return true
	}
	return false
}

// syncTick is the index_sync loop: SyncOnce until nothing is applied or 10 s have passed.
func (m *Manager) syncTick(ctx context.Context) error {
	return m.gated(ctx, func(ctx context.Context) error {
		deadline := time.Now().Add(syncTickBudget)
		for time.Now().Before(deadline) {
			n, err := m.syncer.SyncOnce(ctx, syncBatch)
			if err != nil {
				return err
			}
			if n == 0 {
				return nil
			}
		}
		return nil
	})
}

// maintainTick is the index_maintain loop.
func (m *Manager) maintainTick(ctx context.Context) error { return m.gated(ctx, m.Maintain) }

// verifyTick is the index_verify loop.
func (m *Manager) verifyTick(ctx context.Context) error {
	return m.gated(ctx, func(ctx context.Context) error { return m.Verify(ctx, verifyBatch) })
}

// handleBackfill is the handler of JobBackfill.
func (m *Manager) handleBackfill(ctx context.Context, job jobs.Job) error {
	var p targetPayload
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		return fmt.Errorf("index: backfill payload: %w", err)
	}
	more, err := m.backfill.RunOnce(ctx, p.TargetID, jobBudget)
	if err != nil {
		if reason, ok := ai.ParkReason(ai.RoleEmbed, err); ok {
			return jobs.Park(reason)
		}
		return err
	}
	if more {
		m.enqueue(ctx, JobBackfill, p.TargetID, jobs.PriorityNormal, time.Now().Add(backfillRequeue))
	}
	return nil
}

// handleReindex is the handler of JobReindex: it fills the target from Postgres and enqueues
// itself again until the fill is done.
func (m *Manager) handleReindex(ctx context.Context, job jobs.Job) error {
	var p targetPayload
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		return fmt.Errorf("index: reindex payload: %w", err)
	}
	done, err := m.Fill(ctx, p.TargetID, jobBudget)
	if err != nil {
		return err
	}
	if !done {
		m.enqueue(ctx, JobReindex, p.TargetID, jobs.PriorityBackfill, time.Time{})
	}
	return nil
}

// Fill reconciles the next files of Postgres (Source.FileNodesAfter, 200 at a time, id order) into
// the target at PriorityLow until all are done or budget has passed; done reports the end.
func (m *Manager) Fill(ctx context.Context, targetID uuid.UUID, budget time.Duration) (done bool, err error) {
	deadline := time.Now().Add(budget)
	for first := true; first || time.Now().Before(deadline); first = false {
		finished, work, err := m.fillStep(ctx, targetID)
		if work {
			m.enqueueBackfill(targetID)
		}
		if err != nil || finished {
			return finished, err
		}
	}
	return false, nil
}

// fillStep reconciles one batch of files under the target's lock and records how far the fill got.
func (m *Manager) fillStep(ctx context.Context, targetID uuid.UUID) (finished, work bool, err error) {
	err = WithTargetLock(ctx, m.d.Store, targetID, func(_ pgx.Tx, q *db.Queries) error {
		rows, err := q.ListIndexTargets(ctx)
		if err != nil {
			return fmt.Errorf("index: list the targets: %w", err)
		}
		var t *Target
		for _, c := range targetsFrom(rows) {
			if c.ID == targetID {
				t = &c
			}
		}
		if t == nil || t.State == StateRetiring || t.Filled {
			finished = true
			return nil
		}
		ids, err := m.d.Source.FileNodesAfter(ctx, t.FillAfter, fillBatch)
		if err != nil {
			return err
		}
		for _, id := range ids {
			w, err := m.syncer.Reconcile(ctx, q, *t, id, t.CursorSeq, PriorityLow)
			if err != nil {
				if !skippable(err) {
					return err
				}
				m.d.Logger.Error("index: a file that cannot be indexed is skipped by the fill", "node_id", id.String(),
					"target_id", t.ID.String(), "error", err.Error())
				continue
			}
			work = work || w
		}
		after := t.FillAfter
		if len(ids) > 0 {
			after = ids[len(ids)-1]
		}
		finished = len(ids) < fillBatch
		if err := q.SetIndexTargetFill(ctx, db.SetIndexTargetFillParams{FillAfter: after, Filled: finished, ID: t.ID}); err != nil {
			return fmt.Errorf("index: record the fill: %w", err)
		}
		return nil
	})
	if err != nil {
		return false, false, err
	}
	return finished, work, nil
}

// fromPostgres reports an error of the database or of reaching it.
func fromPostgres(err error) bool {
	var pe *pgconn.PgError
	var ce *pgconn.ConnectError
	return errors.As(err, &pe) || errors.As(err, &ce) || pgconn.Timeout(err)
}
