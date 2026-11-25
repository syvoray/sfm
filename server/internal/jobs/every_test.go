// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package jobs_test

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/store"
)

func TestEveryRunsOncePerIntervalAcrossWorkers(t *testing.T) {
	st, dsn := newStore(t)
	var runs, cur, peak atomic.Int32
	fn := func(context.Context) error {
		runs.Add(1)
		n := cur.Add(1)
		for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
		}
		time.Sleep(50 * time.Millisecond)
		cur.Add(-1)
		return nil
	}
	a, b := jobs.New(st, dsn, fastOptions()), jobs.New(st, dsn, fastOptions())
	a.Every("tick", 300*time.Millisecond, fn)
	b.Every("tick", 300*time.Millisecond, fn)
	start(t, a)
	start(t, b)
	time.Sleep(1500 * time.Millisecond)
	if n := runs.Load(); n < 3 || n > 6 {
		t.Errorf("ran %d times in 1.5s with a 300ms interval on two workers, want 3 to 6", n)
	}
	if peak.Load() != 1 {
		t.Error("two workers ran the task at the same time")
	}
}

func TestEveryRecordsErrorsAndKeepsGoing(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	var calls atomic.Int32
	q.Every("flaky", 200*time.Millisecond, func(context.Context) error {
		if calls.Add(1) == 1 {
			return errors.New("boom")
		}
		return nil
	})
	start(t, q)
	ctx := context.Background()
	waitFor(t, "the failed run", func() bool {
		s, err := st.Queries().GetSchedule(ctx, "flaky")
		return err == nil && s.LastError == "boom"
	})
	waitFor(t, "a later successful run", func() bool {
		s, err := st.Queries().GetSchedule(ctx, "flaky")
		return err == nil && calls.Load() >= 2 && s.LastError == ""
	})
}

func TestEveryWaitsForTheIntervalAcrossRestarts(t *testing.T) {
	st, dsn := newStore(t)
	var runs atomic.Int32
	fn := func(context.Context) error { runs.Add(1); return nil }
	first := jobs.New(st, dsn, fastOptions())
	first.Every("hourly", time.Hour, fn)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- first.Run(ctx) }()
	waitFor(t, "the first run right after start", func() bool { return runs.Load() == 1 })
	cancel()
	if err := recv(t, done); err != nil {
		t.Fatalf("Run = %v", err)
	}

	second := jobs.New(st, dsn, fastOptions())
	second.Every("hourly", time.Hour, fn)
	start(t, second)
	time.Sleep(500 * time.Millisecond)
	if n := runs.Load(); n != 1 {
		t.Errorf("ran %d times; a restart must not run it again before the interval", n)
	}
}

func TestCleanupDeletesOldFinishedJobs(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	c := rawConn(t, dsn)
	finish := func(state, age string) uuid.UUID {
		id := enqueue(t, q, jobs.EnqueueParams{Kind: "k"})
		_, err := c.Exec(context.Background(),
			"UPDATE jobs SET state = $2, finished_at = now() - $3::interval WHERE id = $1", id, state, age)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	oldDone, newDone := finish("done", "25 hours"), finish("done", "1 hour")
	oldFailed, newFailed := finish("failed", "8 days"), finish("failed", "1 day")
	start(t, q)
	gone := func(id uuid.UUID) bool {
		_, err := st.Queries().GetJob(context.Background(), id)
		return errors.Is(err, pgx.ErrNoRows)
	}
	waitFor(t, "the cleanup", func() bool { return gone(oldDone) && gone(oldFailed) })
	if gone(newDone) || gone(newFailed) {
		t.Error("the cleanup deleted recent finished jobs")
	}
}

func TestEveryRunsTasksThatUseAPoolOfOneConnection(t *testing.T) {
	_, dsn := newStore(t)
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	dsn += sep + "pool_max_conns=1"
	small, err := store.Open(context.Background(), dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(small.Close)
	q := jobs.New(small, dsn, fastOptions())
	ran := make(chan error, 1)
	q.Every("uses-the-pool", time.Hour, func(ctx context.Context) error {
		_, err := small.Queries().GetSchedule(ctx, "none") // needs the pool's only connection
		ran <- err
		return nil
	})
	start(t, q)
	if err := recv(t, ran); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("the task's query = %v, want no rows", err)
	}
}
