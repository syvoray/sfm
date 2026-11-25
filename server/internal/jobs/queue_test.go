// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package jobs_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/store/db"
)

func TestEnqueueStoresTheJob(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	node := uuid.Must(uuid.NewV7())
	id := enqueue(t, q, jobs.EnqueueParams{Kind: "k", Payload: map[string]int{"a": 1}, Priority: jobs.PriorityBackfill, NodeID: &node})
	row := job(t, st, id)
	if row.Kind != "k" || row.State != "queued" || row.Attempt != 0 || row.Priority != 10 ||
		!sameJSON(row.Payload, `{"a":1}`) || row.NodeID == nil || *row.NodeID != node {
		t.Errorf("row = %+v, payload %s", row, row.Payload)
	}
	if row := job(t, st, enqueue(t, q, jobs.EnqueueParams{Kind: "k"})); row.Priority != 50 || !sameJSON(row.Payload, `{}`) {
		t.Errorf("defaults: priority %d, payload %s", row.Priority, row.Payload)
	}
}

func TestEnqueueSameUniqueKeyDebounces(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	a := enqueue(t, q, jobs.EnqueueParams{Kind: "analyze", UniqueKey: "v1", Priority: jobs.PriorityBackfill, RunAt: time.Now().Add(time.Hour)})
	b := enqueue(t, q, jobs.EnqueueParams{Kind: "analyze", UniqueKey: "v1", Priority: jobs.PriorityInteractive})
	if a != b {
		t.Fatalf("enqueueing the same key created another job: %s, %s", a, b)
	}
	if row := job(t, st, a); time.Until(row.RunAt) > time.Second || row.Priority != 100 {
		t.Errorf("after the second enqueue: run_at in %v, priority %d", time.Until(row.RunAt), row.Priority)
	}
	if c := enqueue(t, q, jobs.EnqueueParams{Kind: "describe", UniqueKey: "v1"}); c == a {
		t.Error("another kind with the same key must be another job")
	}
	if d, e := enqueue(t, q, jobs.EnqueueParams{Kind: "analyze"}), enqueue(t, q, jobs.EnqueueParams{Kind: "analyze"}); d == e {
		t.Error("jobs without a key must never be merged")
	}
}

func TestEnqueueTxIsVisibleOnlyAfterCommit(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	ctx := context.Background()
	var id uuid.UUID
	err := st.InTx(ctx, func(tx pgx.Tx, _ *db.Queries) error {
		var err error
		if id, err = q.EnqueueTx(ctx, tx, jobs.EnqueueParams{Kind: "k"}); err != nil {
			return err
		}
		if _, err := st.Queries().GetJob(ctx, id); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("job visible outside its transaction before commit: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if job(t, st, id).State != "queued" {
		t.Error("committed job is not queued")
	}
	var lost uuid.UUID
	_ = st.InTx(ctx, func(tx pgx.Tx, _ *db.Queries) error {
		lost, _ = q.EnqueueTx(ctx, tx, jobs.EnqueueParams{Kind: "k"})
		return errors.New("roll back")
	})
	if _, err := st.Queries().GetJob(ctx, lost); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("job of a rolled-back transaction exists: %v", err)
	}
}

func TestPriorityTravelsInContext(t *testing.T) {
	if jobs.PriorityFrom(context.Background(), 50) != 50 ||
		jobs.PriorityFrom(jobs.WithPriority(context.Background(), jobs.PriorityBackfill), 50) != 10 {
		t.Fatal("WithPriority/PriorityFrom round trip")
	}
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	got := make(chan int, 1)
	q.Register("p", func(ctx context.Context, _ jobs.Job) error { got <- jobs.PriorityFrom(ctx, -1); return nil }, jobs.KindOptions{})
	enqueue(t, q, jobs.EnqueueParams{Kind: "p", Priority: jobs.PriorityBackfill})
	start(t, q)
	if p := recv(t, got); p != 10 {
		t.Errorf("handler ctx priority = %d, want 10", p)
	}
}
