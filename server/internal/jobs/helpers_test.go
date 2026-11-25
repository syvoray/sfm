// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package jobs_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

func newStore(t *testing.T) (*store.Store, string) {
	t.Helper()
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)
	if _, err := store.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return st, dsn
}

// fastOptions keeps the queue's timings short for tests.
func fastOptions() jobs.Options {
	return jobs.Options{
		PollInterval: 50 * time.Millisecond, Heartbeat: 50 * time.Millisecond, StaleAfter: time.Second,
		BackoffBase: 10 * time.Millisecond, BackoffMax: 50 * time.Millisecond, ShutdownGrace: 5 * time.Second,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
}

// start runs q until the test ends and fails the test if Run returns an error.
func start(t *testing.T, q *jobs.Queue) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- q.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Run: %v", err)
		}
	})
}

func enqueue(t *testing.T, q *jobs.Queue, p jobs.EnqueueParams) uuid.UUID {
	t.Helper()
	id, err := q.Enqueue(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func job(t *testing.T, st *store.Store, id uuid.UUID) db.GetJobRow {
	t.Helper()
	row, err := st.Queries().GetJob(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func waitState(t *testing.T, st *store.Store, id uuid.UUID, state string) db.GetJobRow {
	t.Helper()
	var row db.GetJobRow
	waitFor(t, "job "+id.String()+" to be "+state, func() bool {
		row = job(t, st, id)
		return row.State == state
	})
	return row
}

func recv[T any](t *testing.T, ch <-chan T) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-time.After(15 * time.Second):
		t.Fatal("timed out waiting on a channel")
		panic("unreachable")
	}
}

// sameJSON compares two JSON documents by value (jsonb normalises spacing and key order).
func sameJSON(got []byte, want string) bool {
	var a, b any
	return json.Unmarshal(got, &a) == nil && json.Unmarshal([]byte(want), &b) == nil && reflect.DeepEqual(a, b)
}
