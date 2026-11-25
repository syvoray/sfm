// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// Queue enqueues jobs and, in Run, executes the registered kinds.
type Queue struct {
	st   *store.Store
	dsn  string
	opts Options

	mu        sync.Mutex
	kinds     map[string]*kind
	onFailed  map[string][]func(ctx context.Context, job Job, err error)
	schedules []schedule
	health    health
	started   atomic.Bool

	sched   scheduler
	metrics *queueMetrics

	execMu    sync.Mutex
	executing map[uuid.UUID]struct{} // the jobs this process runs now: the only ones its heartbeat renews
}

// kind is a registered kind of job and its dispatcher's wake-up signal.
type kind struct {
	name string
	h    Handler
	opts KindOptions
	wake chan struct{} // buffered: one pending wake-up is enough
}

// New does not touch the database; databaseURL is used by Run for its LISTEN connection and the
// connection that runs the periodic tasks. It schedules "jobs-cleanup" hourly (see Options.KeepDone).
func New(st *store.Store, databaseURL string, opts Options) *Queue {
	if opts.WorkerID == "" {
		opts.WorkerID = defaultWorkerID()
	}
	defaults := []struct {
		v   *time.Duration
		def time.Duration
	}{
		{&opts.PollInterval, 5 * time.Second}, {&opts.Heartbeat, 10 * time.Second},
		{&opts.StaleAfter, time.Minute}, {&opts.BackoffBase, 10 * time.Second},
		{&opts.BackoffMax, time.Hour}, {&opts.ShutdownGrace, 15 * time.Second},
		{&opts.KeepDone, 24 * time.Hour}, {&opts.KeepFailed, 168 * time.Hour},
	}
	for _, d := range defaults {
		if *d.v <= 0 {
			*d.v = d.def
		}
	}
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	q := &Queue{
		st: st, dsn: databaseURL, opts: opts,
		kinds: map[string]*kind{}, onFailed: map[string][]func(context.Context, Job, error){},
		metrics: newQueueMetrics(), executing: map[uuid.UUID]struct{}{},
	}
	q.Every("jobs-cleanup", time.Hour, q.cleanup)
	return q
}

// defaultWorkerID is "<hostname>-<pid>-<8 random hex>": two Queues in one process are two workers.
func defaultWorkerID() string {
	host, err := os.Hostname()
	if err != nil {
		host = "unknown"
	}
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return fmt.Sprintf("%s-%d-%s", host, os.Getpid(), hex.EncodeToString(b))
}

// Register makes Run execute jobs of kind with h. Registering after Run started, or twice for
// one kind, is a programming error and panics.
func (q *Queue) Register(kindName string, h Handler, opts KindOptions) {
	if q.started.Load() {
		panic("jobs: Register after Run started: " + kindName)
	}
	if opts.Concurrency <= 0 {
		opts.Concurrency = 1
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 5 * time.Minute
	}
	if opts.MaxAttempts <= 0 {
		opts.MaxAttempts = 5
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	if _, dup := q.kinds[kindName]; dup {
		panic("jobs: kind registered twice: " + kindName)
	}
	q.kinds[kindName] = &kind{name: kindName, h: h, opts: opts, wake: make(chan struct{}, 1)}
}

// OnFailed registers fn, called once when a job of kind is marked failed.
func (q *Queue) OnFailed(kindName string, fn func(ctx context.Context, job Job, err error)) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.onFailed[kindName] = append(q.onFailed[kindName], fn)
}

// Enqueue adds a job in its own transaction.
func (q *Queue) Enqueue(ctx context.Context, p EnqueueParams) (uuid.UUID, error) {
	var id uuid.UUID
	err := q.st.InTx(ctx, func(tx pgx.Tx, _ *db.Queries) error {
		var err error
		id, err = q.EnqueueTx(ctx, tx, p)
		return err
	})
	if err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

// EnqueueTx adds a job inside the caller's transaction: it exists, and the workers hear of it,
// only when that transaction commits.
func (q *Queue) EnqueueTx(ctx context.Context, tx pgx.Tx, p EnqueueParams) (uuid.UUID, error) {
	payload := p.Payload
	if payload == nil {
		payload = struct{}{}
	}
	raw, err := json.Marshal(payload)
	if err != nil {
		return uuid.Nil, fmt.Errorf("jobs: encode payload of %s: %w", p.Kind, err)
	}
	priority := p.Priority
	if priority == 0 {
		priority = PriorityNormal
	}
	delay := 0.0
	if !p.RunAt.IsZero() {
		delay = time.Until(p.RunAt).Seconds()
	}
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, fmt.Errorf("jobs: id: %w", err)
	}
	qq := q.st.Queries().WithTx(tx)
	got, err := qq.EnqueueJob(ctx, db.EnqueueJobParams{
		ID: id, Kind: p.Kind, Payload: raw, Priority: int32(priority), DelaySeconds: delay,
		UniqueKey: p.UniqueKey, NodeID: p.NodeID,
	})
	if err != nil {
		return uuid.Nil, fmt.Errorf("jobs: enqueue %s: %w", p.Kind, err)
	}
	if delay <= 0 {
		// NOTIFY is delivered at commit: the workers wake once the job is visible.
		if err := qq.NotifyJobs(ctx, p.Kind); err != nil {
			return uuid.Nil, fmt.Errorf("jobs: notify %s: %w", p.Kind, err)
		}
	}
	return got, nil
}

// Release returns the jobs parked under reason to the queue.
func (q *Queue) Release(ctx context.Context, reason string) (released int, err error) {
	kinds, err := q.st.Queries().ReleaseParkedJobs(ctx, reason)
	if err != nil {
		return 0, fmt.Errorf("jobs: release %s: %w", reason, err)
	}
	notified := map[string]bool{}
	for _, k := range kinds {
		if notified[k] {
			continue
		}
		notified[k] = true
		if err := q.st.Queries().NotifyJobs(ctx, k); err != nil {
			return len(kinds), fmt.Errorf("jobs: notify %s: %w", k, err)
		}
		q.wakeLocal(k)
	}
	return len(kinds), nil
}

// wakeLocal pokes this process's dispatcher of kind, if it runs here.
func (q *Queue) wakeLocal(kindName string) {
	q.mu.Lock()
	k := q.kinds[kindName]
	q.mu.Unlock()
	if k != nil {
		select {
		case k.wake <- struct{}{}:
		default:
		}
	}
}

// track and untrack bracket the execution of a claimed job, from the claim to the write of its
// outcome. A job untracked while still running in the database (its outcome could not be
// written) stops getting heartbeats and is reclaimed after StaleAfter.
func (q *Queue) track(id uuid.UUID) {
	q.execMu.Lock()
	defer q.execMu.Unlock()
	q.executing[id] = struct{}{}
}

func (q *Queue) untrack(id uuid.UUID) {
	q.execMu.Lock()
	defer q.execMu.Unlock()
	delete(q.executing, id)
}

func (q *Queue) executingIDs() []uuid.UUID {
	q.execMu.Lock()
	defer q.execMu.Unlock()
	ids := make([]uuid.UUID, 0, len(q.executing))
	for id := range q.executing {
		ids = append(ids, id)
	}
	return ids
}
