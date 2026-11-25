// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package jobs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/syvoray/sfm/server/internal/store/db"
)

// maxLastError bounds jobs.last_error.
const maxLastError = 2000

// outcomeTimeout bounds the query that records how an attempt ended, which runs even when the
// queue is shutting down.
const outcomeTimeout = 10 * time.Second

// Run blocks until ctx is done; nil on a clean stop. It runs one dispatcher per registered kind,
// the LISTEN connection that wakes them, the heartbeat that reclaims jobs of lost workers and the
// periodic tasks, and on shutdown waits up to ShutdownGrace for the handlers still running.
func (q *Queue) Run(ctx context.Context) error {
	q.started.Store(true)
	q.setRunning(true)
	defer q.setRunning(false)
	q.mu.Lock()
	kinds := make([]*kind, 0, len(q.kinds))
	for _, k := range q.kinds {
		kinds = append(kinds, k)
	}
	schedules := append([]schedule(nil), q.schedules...)
	q.mu.Unlock()
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		q.listen(ctx)
	}()
	go func() {
		defer wg.Done()
		q.heartbeat(ctx)
	}()
	for _, k := range kinds {
		wg.Add(1)
		go func() {
			defer wg.Done()
			q.dispatch(ctx, k)
		}()
	}
	for _, s := range schedules {
		wg.Add(1)
		go func() {
			defer wg.Done()
			q.every(ctx, s)
		}()
	}
	wg.Wait()
	q.sched.close()
	return nil
}

// dispatch claims jobs of one kind while it has free slots, and runs each in a goroutine.
func (q *Queue) dispatch(ctx context.Context, k *kind) {
	log := q.opts.Logger.With(slog.String("kind", k.name))
	var running sync.WaitGroup
	slots := make(chan struct{}, k.opts.Concurrency)
	freed := make(chan struct{}, 1)
	poll := time.NewTimer(q.opts.PollInterval)
	defer poll.Stop()
	for ctx.Err() == nil {
		if free := k.opts.Concurrency - len(slots); free > 0 {
			rows, err := q.st.Queries().ClaimJobs(ctx, db.ClaimJobsParams{Kind: k.name, MaxJobs: int32(free), WorkerID: q.opts.WorkerID})
			if err != nil && ctx.Err() == nil {
				log.Warn("claiming jobs failed", slog.String("error", err.Error()))
			}
			for _, row := range rows {
				q.track(row.ID)
				slots <- struct{}{}
				running.Add(1)
				go func() {
					defer running.Done()
					defer func() {
						q.untrack(row.ID)
						<-slots
						select {
						case freed <- struct{}{}:
						default:
						}
					}()
					q.execute(ctx, k, row)
				}()
			}
			if err == nil && len(rows) == free {
				continue // there may be more due jobs than free slots: look again at once
			}
		}
		if !poll.Stop() {
			select {
			case <-poll.C:
			default:
			}
		}
		poll.Reset(q.opts.PollInterval)
		select {
		case <-ctx.Done():
		case <-k.wake:
		case <-freed:
		case <-poll.C:
		}
	}
	done := make(chan struct{})
	go func() {
		running.Wait()
		close(done)
	}()
	grace := time.NewTimer(q.opts.ShutdownGrace)
	defer grace.Stop()
	select {
	case <-done:
	case <-grace.C:
		log.Warn("jobs still running at the end of the shutdown grace; another worker will reclaim them")
	}
}

// execute runs one claimed attempt and records its outcome.
func (q *Queue) execute(runCtx context.Context, k *kind, row db.ClaimJobsRow) {
	j := Job{ID: row.ID, Kind: row.Kind, Payload: row.Payload, Attempt: int(row.Attempt), NodeID: row.NodeID}
	if j.Attempt > k.opts.MaxAttempts {
		// Every worker that ran it died while it ran (Task 4 reclaims such jobs).
		q.count(j, outcomeFailed)
		q.fail(runCtx, k, j, fmt.Errorf("abandoned after %d attempts: the worker running it was lost", j.Attempt-1))
		return
	}
	ctx, cancel := context.WithTimeout(WithPriority(runCtx, int(row.Priority)), k.opts.Timeout)
	began := time.Now()
	err := q.call(ctx, k, j)
	q.metrics.duration.WithLabelValues(k.name).Observe(time.Since(began).Seconds())
	cancel()
	q.settle(runCtx, k, j, err)
}

// call runs the handler, turning a panic into an error.
func (q *Queue) call(ctx context.Context, k *kind, j Job) (err error) {
	defer func() {
		if r := recover(); r != nil {
			q.opts.Logger.Error("job panicked", slog.String("kind", j.Kind), slog.String("job_id", j.ID.String()),
				slog.String("panic", fmt.Sprint(r)), slog.String("stack", string(debug.Stack())))
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	return k.h(ctx, j)
}

// settle records how an attempt ended (the table in the plan of P02 part B, Task 3).
func (q *Queue) settle(runCtx context.Context, k *kind, j Job, err error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(runCtx), outcomeTimeout)
	defer cancel()
	qq := q.st.Queries()
	var parked parkError
	var retry retryError
	switch {
	case err != nil && runCtx.Err() != nil:
		q.count(j, outcomeInterrupted)
		q.requeue(ctx, j, -1, 0, "interrupted by shutdown")
	case err == nil:
		q.count(j, outcomeDone)
		n, ferr := qq.FinishJob(ctx, db.FinishJobParams{ID: j.ID, WorkerID: q.opts.WorkerID})
		q.recorded(j, "finish", n, ferr)
	case errors.As(err, &parked):
		q.count(j, outcomeParked)
		n, perr := qq.ParkJob(ctx, db.ParkJobParams{ID: j.ID, WorkerID: q.opts.WorkerID, Reason: parked.reason})
		if isUniqueViolation(perr) {
			n, perr = qq.SupersedeJob(ctx, db.SupersedeJobParams{ID: j.ID, WorkerID: q.opts.WorkerID})
		}
		q.recorded(j, "park", n, perr)
	case j.Attempt >= k.opts.MaxAttempts:
		q.count(j, outcomeFailed)
		q.fail(ctx, k, j, err)
	case errors.As(err, &retry):
		q.count(j, outcomeRetry)
		q.requeue(ctx, j, 0, retry.after, err.Error())
	default:
		q.count(j, outcomeRetry)
		q.requeue(ctx, j, 0, q.backoff(j.Attempt), err.Error())
	}
}

func (q *Queue) requeue(ctx context.Context, j Job, attemptDelta int32, delay time.Duration, lastError string) {
	qq := q.st.Queries()
	n, err := qq.RequeueJob(ctx, db.RequeueJobParams{
		ID: j.ID, WorkerID: q.opts.WorkerID, AttemptDelta: attemptDelta, DelaySeconds: delay.Seconds(),
		LastError: clean(lastError),
	})
	if isUniqueViolation(err) {
		n, err = qq.SupersedeJob(ctx, db.SupersedeJobParams{ID: j.ID, WorkerID: q.opts.WorkerID})
	}
	q.recorded(j, "requeue", n, err)
}

// fail marks the job failed and, when it was this worker's, runs the OnFailed hooks.
func (q *Queue) fail(runCtx context.Context, k *kind, j Job, cause error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(runCtx), outcomeTimeout)
	defer cancel()
	n, err := q.st.Queries().FailJob(ctx, db.FailJobParams{ID: j.ID, WorkerID: q.opts.WorkerID, LastError: clean(cause.Error())})
	q.recorded(j, "fail", n, err)
	if err != nil || n == 0 {
		return
	}
	q.mu.Lock()
	hooks := append([]func(context.Context, Job, error){}, q.onFailed[k.name]...)
	q.mu.Unlock()
	for _, fn := range hooks {
		fn(ctx, j, cause)
	}
}

// recorded logs an outcome query that failed or found the job taken over by another worker.
func (q *Queue) recorded(j Job, what string, rows int64, err error) {
	log := q.opts.Logger.With(slog.String("kind", j.Kind), slog.String("job_id", j.ID.String()))
	switch {
	case err != nil:
		log.Error("recording a job outcome failed", slog.String("outcome", what), slog.String("error", err.Error()))
	case rows == 0:
		log.Warn("job was taken over by another worker before its outcome was recorded", slog.String("outcome", what))
	}
}

// backoff is BackoffBase·2^(attempt−1), at most BackoffMax.
func (q *Queue) backoff(attempt int) time.Duration {
	d := q.opts.BackoffBase
	for i := 1; i < attempt && d < q.opts.BackoffMax; i++ {
		d *= 2
	}
	return min(d, q.opts.BackoffMax)
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// clean makes an error message storable: valid UTF-8 without NUL (PostgreSQL text refuses
// both), at most maxLastError bytes cut at a character boundary.
func clean(s string) string {
	s = strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "�")
	if len(s) <= maxLastError {
		return s
	}
	cut := maxLastError
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
