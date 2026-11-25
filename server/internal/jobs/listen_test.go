// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package jobs_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/jobs"
)

func rawConn(t *testing.T, dsn string) *pgx.Conn {
	t.Helper()
	c, err := pgx.Connect(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	return c
}

// listeners returns the backend pids whose last statement was the queue's LISTEN.
func listeners(t *testing.T, c *pgx.Conn) []int32 {
	t.Helper()
	rows, err := c.Query(context.Background(),
		"SELECT pid FROM pg_stat_activity WHERE datname = current_database() AND query = 'LISTEN sfm_jobs'")
	if err != nil {
		t.Fatal(err)
	}
	pids, err := pgx.CollectRows(rows, pgx.RowTo[int32])
	if err != nil {
		t.Fatal(err)
	}
	return pids
}

func TestNotifyWakesWorkerBeforePoll(t *testing.T) {
	st, dsn := newStore(t)
	opts := fastOptions()
	opts.PollInterval = time.Minute // only a notification can wake the worker in time
	q := jobs.New(st, dsn, opts)
	ran := make(chan struct{}, 1)
	q.Register("n", func(context.Context, jobs.Job) error { ran <- struct{}{}; return nil }, jobs.KindOptions{})
	start(t, q)
	c := rawConn(t, dsn)
	waitFor(t, "the LISTEN connection", func() bool { return len(listeners(t, c)) == 1 })
	enqueue(t, q, jobs.EnqueueParams{Kind: "n"})
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		t.Fatal("the job did not run within 5s: NOTIFY did not wake the worker")
	}
}

func TestListenerReconnectsAfterItsConnectionDies(t *testing.T) {
	st, dsn := newStore(t)
	opts := fastOptions()
	opts.PollInterval = time.Minute
	q := jobs.New(st, dsn, opts)
	ran := make(chan struct{}, 1)
	q.Register("n", func(context.Context, jobs.Job) error { ran <- struct{}{}; return nil }, jobs.KindOptions{})
	start(t, q)
	c := rawConn(t, dsn)
	var first []int32
	waitFor(t, "the LISTEN connection", func() bool { first = listeners(t, c); return len(first) == 1 })
	if _, err := c.Exec(context.Background(), "SELECT pg_terminate_backend($1)", first[0]); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "a new LISTEN connection", func() bool {
		p := listeners(t, c)
		return len(p) == 1 && p[0] != first[0]
	})
	enqueue(t, q, jobs.EnqueueParams{Kind: "n"})
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		t.Fatal("the job did not run after the listener reconnected")
	}
}
