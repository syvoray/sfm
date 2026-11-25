// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline_test

import (
	"context"
	"io"
	"log/slog"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/events"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/testutil/filestest"
)

type fakePublisher struct {
	mu     sync.Mutex
	events []events.Event
}

func (f *fakePublisher) Publish(e events.Event) {
	f.mu.Lock()
	f.events = append(f.events, e)
	f.mu.Unlock()
}

func (f *fakePublisher) all() []events.Event {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.events)
}

type env struct {
	w    *filestest.World
	q    *jobs.Queue
	runs *pipeline.Runs
	arts *pipeline.Artifacts
	pub  *fakePublisher
	log  *slog.Logger
}

// newEnv builds the pipeline over a files world; with hook, new versions start runs.
func newEnv(t *testing.T, hook bool) *env {
	t.Helper()
	w := filestest.New(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	e := &env{w: w, pub: &fakePublisher{}, log: log, arts: pipeline.NewArtifacts(w.Store),
		q: jobs.New(w.Store, w.DSN, jobs.Options{PollInterval: 50 * time.Millisecond, BackoffBase: time.Millisecond,
			BackoffMax: 10 * time.Millisecond, Logger: log})}
	e.runs = pipeline.NewRuns(w.Store, w.Files, e.pub, log)
	if hook {
		w.Files.OnVersionCreated(e.runs.NewVersionHook(e.q))
	}
	return e
}

func rawConn(t *testing.T, dsn string) *pgx.Conn {
	t.Helper()
	c, err := pgx.Connect(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	return c
}

type probeJob struct {
	ID       uuid.UUID
	State    string
	Priority int32
	Payload  []byte
	NodeID   *uuid.UUID
}

// probeJobs lists the probe jobs of a version, oldest first.
func probeJobs(t *testing.T, dsn string, versionID uuid.UUID) []probeJob {
	t.Helper()
	rows, err := rawConn(t, dsn).Query(context.Background(),
		`SELECT id, state, priority, payload, node_id FROM jobs WHERE kind = 'probe' AND unique_key = $1 ORDER BY created_at`,
		versionID.String())
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[probeJob])
	if err != nil {
		t.Fatal(err)
	}
	return out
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

func ptr[T any](v T) *T { return &v }
