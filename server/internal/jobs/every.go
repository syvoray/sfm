// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/store/db"
)

// maxCheckEvery bounds the time between two checks of a periodic task.
const maxCheckEvery = time.Minute

// schedule is a periodic task registered with Every.
type schedule struct {
	name     string
	interval time.Duration
	fn       func(ctx context.Context) error
}

// scheduler runs the periodic tasks of one Queue, one at a time, on a connection of its own (not
// from the pool) that holds the advisory lock of the task being run. A task uses the pool while
// the lock is held: holding a pool connection through every task due at once (all of them, on
// the first start) could leave nothing for the tasks themselves on a small pool.
type scheduler struct {
	mu   sync.Mutex
	conn *pgx.Conn // nil until the first check and after a failed one
}

// Every runs fn at the given interval on exactly one worker at a time (Postgres advisory lock).
// Each Run checks every min(interval, 1m), and once right away; under the lock it runs fn only when
// the schedule's last run, shared by all workers in job_schedules, is older than interval. An error
// from fn is recorded and logged; the next run still waits for the interval.
//
// Calling Every after Run started, twice with one name, or with an interval that is not positive is
// a programming error and panics. A run that shutdown interrupts (fn returns an error once Run's
// context is done) is not recorded: the next start runs it again.
func (q *Queue) Every(name string, interval time.Duration, fn func(ctx context.Context) error) {
	if q.started.Load() {
		panic("jobs: Every after Run started: " + name)
	}
	if interval <= 0 {
		panic("jobs: Every needs a positive interval: " + name)
	}
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, s := range q.schedules {
		if s.name == name {
			panic("jobs: periodic task registered twice: " + name)
		}
	}
	q.schedules = append(q.schedules, schedule{name: name, interval: interval, fn: fn})
}

// every checks s right away and then every min(interval, 1m) until ctx is done.
func (q *Queue) every(ctx context.Context, s schedule) {
	t := time.NewTicker(min(s.interval, maxCheckEvery))
	defer t.Stop()
	for {
		q.check(ctx, s)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// check runs s if no other worker holds its lock and its last run is older than its interval.
func (q *Queue) check(ctx context.Context, s schedule) {
	q.sched.mu.Lock()
	defer q.sched.mu.Unlock()
	if ctx.Err() != nil {
		return
	}
	if err := q.checkLocked(ctx, s); err != nil {
		q.sched.drop() // the connection may be unusable: the next check opens another
		if ctx.Err() == nil {
			q.opts.Logger.Warn("checking a periodic task failed", slog.String("task", s.name), slog.String("error", err.Error()))
		}
	}
}

// checkLocked is check under sched.mu. The transaction holds the advisory lock until COMMIT, and
// its now() is the start of the check: that is the last_run_at TouchSchedule records.
func (q *Queue) checkLocked(ctx context.Context, s schedule) error {
	if q.sched.conn == nil {
		conn, err := q.connect(ctx)
		if err != nil {
			return err
		}
		q.sched.conn = conn
	}
	tx, err := q.sched.conn.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), outcomeTimeout)
		defer cancel()
		_ = tx.Rollback(rctx) // nothing to do after a commit
	}()
	qq := db.New(tx)
	locked, err := qq.TryLockSchedule(ctx, s.name)
	if err != nil || !locked {
		return err
	}
	due, err := qq.ScheduleIsDue(ctx, db.ScheduleIsDueParams{Name: s.name, IntervalSeconds: s.interval.Seconds()})
	if err != nil || !due {
		return err
	}
	runErr := q.runTask(ctx, s)
	if runErr != nil && ctx.Err() != nil {
		return nil // interrupted by shutdown: not recorded
	}
	outcome, lastError := "ok", ""
	if runErr != nil {
		outcome, lastError = "error", clean(runErr.Error())
		q.opts.Logger.Error("periodic task failed", slog.String("task", s.name), slog.String("error", runErr.Error()))
	}
	// Counted before the commit: whoever sees the run in job_schedules sees it counted.
	q.metrics.scheduled.WithLabelValues(s.name, outcome).Inc()
	// The run happened: record it even if shutdown began meanwhile.
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), outcomeTimeout)
	defer cancel()
	if err := qq.TouchSchedule(rctx, db.TouchScheduleParams{Name: s.name, LastError: lastError}); err != nil {
		return err
	}
	return tx.Commit(rctx)
}

// runTask runs the task, turning a panic into an error.
func (q *Queue) runTask(ctx context.Context, s schedule) (err error) {
	defer func() {
		if r := recover(); r != nil {
			q.opts.Logger.Error("periodic task panicked", slog.String("task", s.name),
				slog.String("panic", fmt.Sprint(r)), slog.String("stack", string(debug.Stack())))
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return s.fn(ctx)
}

// drop closes the scheduler's connection, if any. The caller holds mu.
func (s *scheduler) drop() {
	if s.conn == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = s.conn.Close(ctx)
	s.conn = nil
}

func (s *scheduler) close() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.drop()
}

// cleanup deletes the done jobs finished more than KeepDone ago and the failed ones finished more
// than KeepFailed ago (the "jobs-cleanup" task that New schedules).
func (q *Queue) cleanup(ctx context.Context) error {
	n, err := q.st.Queries().DeleteFinishedJobs(ctx, db.DeleteFinishedJobsParams{
		DoneSeconds: q.opts.KeepDone.Seconds(), FailedSeconds: q.opts.KeepFailed.Seconds(),
	})
	if err != nil {
		return fmt.Errorf("jobs: delete finished jobs: %w", err)
	}
	if n > 0 {
		q.opts.Logger.Info("deleted old finished jobs", slog.Int64("jobs", n))
	}
	return nil
}
