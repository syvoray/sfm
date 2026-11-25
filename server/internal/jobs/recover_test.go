// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package jobs_test

import (
	"context"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/store"
)

// abandon makes id look like a job whose worker died a minute ago, after attempt attempts.
func abandon(t *testing.T, dsn string, id uuid.UUID, attempt int) {
	t.Helper()
	_, err := rawConn(t, dsn).Exec(context.Background(), `UPDATE jobs
		SET state = 'running', attempt = $2, locked_by = 'dead-worker', locked_at = now() - interval '1 minute'
		WHERE id = $1`, id, attempt)
	if err != nil {
		t.Fatal(err)
	}
}

func TestReclaimsJobsOfDeadWorker(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	attempt := make(chan int, 1)
	q.Register("r", func(_ context.Context, j jobs.Job) error { attempt <- j.Attempt; return nil }, jobs.KindOptions{MaxAttempts: 3})
	id := enqueue(t, q, jobs.EnqueueParams{Kind: "r"})
	abandon(t, dsn, id, 1)
	start(t, q)
	if a := recv(t, attempt); a != 2 {
		t.Errorf("attempt = %d, want 2 (the dead worker's attempt stays consumed)", a)
	}
	waitState(t, st, id, "done")
}

func TestJobThatKeepsKillingWorkersFails(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	q.Register("killer", func(context.Context, jobs.Job) error {
		t.Error("the handler must not run again after MaxAttempts lost workers")
		return nil
	}, jobs.KindOptions{MaxAttempts: 3})
	failed := make(chan string, 1)
	q.OnFailed("killer", func(_ context.Context, _ jobs.Job, err error) { failed <- err.Error() })
	id := enqueue(t, q, jobs.EnqueueParams{Kind: "killer"})
	abandon(t, dsn, id, 3)
	start(t, q)
	row := waitState(t, st, id, "failed")
	if row.LastError != "abandoned after 3 attempts: the worker running it was lost" {
		t.Errorf("last_error = %q", row.LastError)
	}
	if msg := recv(t, failed); !strings.HasPrefix(msg, "abandoned") {
		t.Errorf("OnFailed got %q", msg)
	}
}

func TestHeartbeatKeepsALongJobOwned(t *testing.T) {
	st, dsn := newStore(t)
	opts := fastOptions()
	opts.StaleAfter = 300 * time.Millisecond
	var runs atomic.Int32
	h := func(context.Context, jobs.Job) error { runs.Add(1); time.Sleep(1500 * time.Millisecond); return nil }
	a, b := jobs.New(st, dsn, opts), jobs.New(st, dsn, opts)
	a.Register("long", h, jobs.KindOptions{Timeout: 10 * time.Second})
	b.Register("long", h, jobs.KindOptions{Timeout: 10 * time.Second})
	id := enqueue(t, a, jobs.EnqueueParams{Kind: "long"})
	start(t, a)
	start(t, b)
	waitState(t, st, id, "done")
	if n := runs.Load(); n != 1 {
		t.Errorf("the job ran %d times; the heartbeat should keep it with its worker", n)
	}
}

func TestStaleJobWithANewerTwinIsSuperseded(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	q.Register("other", func(context.Context, jobs.Job) error { return nil }, jobs.KindOptions{})
	old := enqueue(t, q, jobs.EnqueueParams{Kind: "k", UniqueKey: "same"})
	abandon(t, dsn, old, 1)
	newer := enqueue(t, q, jobs.EnqueueParams{Kind: "k", UniqueKey: "same"})
	if newer == old {
		t.Fatal("a running job must not absorb a new enqueue of its key")
	}
	start(t, q)
	if row := waitState(t, st, old, "done"); !strings.Contains(row.LastError, "superseded") {
		t.Errorf("old job last_error = %q", row.LastError)
	}
	if row := job(t, st, newer); row.State != "queued" {
		t.Errorf("newer job state = %s", row.State)
	}
}

func TestHealthFollowsTheHeartbeat(t *testing.T) {
	_, dsn := newStore(t)
	// A store of its own, so the test can cut this queue off the database.
	own, err := store.Open(context.Background(), dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	opts := fastOptions()
	opts.StaleAfter = 300 * time.Millisecond
	q := jobs.New(own, dsn, opts)
	if err := q.Health(); err == nil || err.Error() != "jobs: the queue is not running" {
		t.Fatalf("Health before Run = %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- q.Run(ctx) }()
	waitFor(t, "a healthy queue", func() bool { return q.Health() == nil })
	own.Close() // every query of this queue fails from now on
	waitFor(t, "an unhealthy queue", func() bool {
		err := q.Health()
		return err != nil && strings.HasPrefix(err.Error(), "jobs: no heartbeat for ")
	})
	cancel()
	if err := recv(t, done); err != nil {
		t.Errorf("Run = %v, want nil after cancel", err)
	}
	if err := q.Health(); err == nil || err.Error() != "jobs: the queue is not running" {
		t.Errorf("Health after Run = %v", err)
	}
}

func TestHealthCountsFromTheStartUntilAHeartbeatGetsThrough(t *testing.T) {
	_, dsn := newStore(t)
	own, err := store.Open(context.Background(), dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	own.Close() // no heartbeat of this queue ever reaches the database
	q := jobs.New(own, dsn, fastOptions())
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- q.Run(ctx) }()
	defer func() {
		cancel()
		_ = recv(t, done)
	}()
	waitFor(t, "a running queue", func() bool {
		err := q.Health()
		return err != nil && err.Error() != "jobs: the queue is not running"
	})
	want := regexp.MustCompile(`^jobs: no heartbeat for [0-9]s: `)
	if err := q.Health(); err == nil || !want.MatchString(err.Error()) {
		t.Errorf("Health = %v, want a match of %v", err, want)
	}
}

func TestOrphanedJobOfALiveWorkerIsReclaimed(t *testing.T) {
	st, dsn := newStore(t)
	opts := fastOptions()
	opts.WorkerID = "live-worker"
	q := jobs.New(st, dsn, opts)
	ran := make(chan int, 1)
	q.Register("o", func(_ context.Context, j jobs.Job) error { ran <- j.Attempt; return nil }, jobs.KindOptions{})
	id := enqueue(t, q, jobs.EnqueueParams{Kind: "o"})
	// As if this worker had claimed it and then could not write its outcome (the database was
	// down at that moment): running, locked by this very worker, executed by nobody.
	if _, err := rawConn(t, dsn).Exec(context.Background(), `UPDATE jobs
		SET state = 'running', attempt = 1, locked_by = 'live-worker', locked_at = now() WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	start(t, q)
	if a := recv(t, ran); a != 2 {
		t.Errorf("attempt = %d, want 2", a)
	}
	waitState(t, st, id, "done")
}

func TestStaleTwinsLeaveTheNewestQueued(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions()) // no handler for these kinds: what goes back to the queue stays there
	older := enqueue(t, q, jobs.EnqueueParams{Kind: "k", UniqueKey: "same"})
	abandon(t, dsn, older, 1)
	newer := enqueue(t, q, jobs.EnqueueParams{Kind: "k", UniqueKey: "same"})
	abandon(t, dsn, newer, 1)
	unrelated := enqueue(t, q, jobs.EnqueueParams{Kind: "x"})
	abandon(t, dsn, unrelated, 1)
	start(t, q)
	waitState(t, st, unrelated, "queued") // a reclaim stuck on the twins would never get here
	waitState(t, st, newer, "queued")
	if row := waitState(t, st, older, "done"); !strings.Contains(row.LastError, "superseded") {
		t.Errorf("older twin last_error = %q", row.LastError)
	}
}
