// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/syvoray/sfm/server/internal/store/db"
)

// errNotRunning is what Health answers outside Run.
var errNotRunning = errors.New("jobs: the queue is not running")

// health is what Health reads, under Queue.mu.
type health struct {
	running   bool
	startedAt time.Time // when Run started: the reference until a heartbeat gets through
	lastBeat  time.Time // last HeartbeatJobs that reached the database
	lastErr   error     // last heartbeat round error
}

// Health is nil while Run is running and its last heartbeat round reached the database less than
// StaleAfter ago. Past that, other workers reclaim this worker's jobs: it is alive but not working.
// Until a first round gets through, it is an error that counts from the start of Run.
// The worker's GET /healthz answers with it (Task 13; contract §3.5).
func (q *Queue) Health() error {
	q.mu.Lock()
	defer q.mu.Unlock()
	if !q.health.running {
		return errNotRunning
	}
	if q.health.lastBeat.IsZero() || time.Since(q.health.lastBeat) >= q.opts.StaleAfter {
		last := q.health.lastBeat
		if last.IsZero() {
			last = q.health.startedAt
		}
		cause := q.health.lastErr
		if cause == nil {
			cause = errors.New("no heartbeat round reached the database")
		}
		return fmt.Errorf("jobs: no heartbeat for %s: %w", time.Since(last).Round(time.Second), cause)
	}
	return nil
}

func (q *Queue) setRunning(running bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.health.running = running
	if running {
		q.health.startedAt, q.health.lastBeat, q.health.lastErr = time.Now(), time.Time{}, nil
	}
}

// heartbeat runs a round when Run starts and then every Heartbeat until ctx is done.
func (q *Queue) heartbeat(ctx context.Context) {
	t := time.NewTicker(q.opts.Heartbeat)
	defer t.Stop()
	for {
		q.beat(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// beat renews the jobs this process is executing, then takes back the running jobs that got no
// heartbeat for StaleAfter, from dead workers and from live ones that lost track of them: per
// key, the newest goes back to the queue (its attempt stays spent) and the others are finished as
// superseded. Errors are logged; the queue goes on.
func (q *Queue) beat(ctx context.Context) {
	qq := q.st.Queries()
	_, err := qq.HeartbeatJobs(ctx, db.HeartbeatJobsParams{WorkerID: q.opts.WorkerID, Ids: q.executingIDs()})
	q.mu.Lock()
	if err == nil {
		q.health.lastBeat, q.health.lastErr = time.Now(), nil
	} else {
		q.health.lastErr = err
	}
	q.mu.Unlock()
	if err != nil {
		if ctx.Err() == nil {
			q.opts.Logger.Warn("job heartbeat failed", slog.String("error", err.Error()))
		}
		return
	}
	stale := q.opts.StaleAfter.Seconds()
	reclaimed, err := qq.ReclaimStaleJobs(ctx, stale)
	if err != nil {
		if ctx.Err() == nil {
			q.opts.Logger.Warn("reclaiming jobs of lost workers failed", slog.String("error", err.Error()))
		}
		return
	}
	for _, r := range reclaimed {
		log := q.opts.Logger.With(slog.String("job_id", r.ID.String()), slog.String("kind", r.Kind))
		if !r.Requeued {
			log.Warn("job of a lost worker finished: a newer job with the same key replaces it")
			continue
		}
		log.Warn("job of a lost worker returned to the queue")
		q.metrics.reclaimed.WithLabelValues(r.Kind).Inc()
		q.wakeLocal(r.Kind)
	}
}
