// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package jobs_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/store/db"
)

func TestRunExecutesJobAndMarksItDone(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	got := make(chan jobs.Job, 1)
	q.Register("echo", func(_ context.Context, j jobs.Job) error { got <- j; return nil }, jobs.KindOptions{})
	node := uuid.Must(uuid.NewV7())
	id := enqueue(t, q, jobs.EnqueueParams{Kind: "echo", Payload: map[string]string{"x": "y"}, NodeID: &node})
	start(t, q)
	j := recv(t, got)
	if j.ID != id || j.Kind != "echo" || j.Attempt != 1 || !sameJSON(j.Payload, `{"x":"y"}`) || j.NodeID == nil || *j.NodeID != node {
		t.Errorf("job = %+v, payload %s", j, j.Payload)
	}
	waitState(t, st, id, "done")
}

func TestHigherPriorityRunsFirst(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	var mu sync.Mutex
	var order []string
	q.Register("p", func(_ context.Context, j jobs.Job) error {
		var p struct{ Name string }
		_ = json.Unmarshal(j.Payload, &p)
		mu.Lock()
		order = append(order, p.Name)
		mu.Unlock()
		return nil
	}, jobs.KindOptions{Concurrency: 1})
	for _, j := range []struct {
		name string
		prio int
	}{{"import-1", jobs.PriorityBackfill}, {"upload", jobs.PriorityNormal}, {"import-2", jobs.PriorityBackfill}, {"user", jobs.PriorityInteractive}} {
		enqueue(t, q, jobs.EnqueueParams{Kind: "p", Payload: map[string]string{"Name": j.name}, Priority: j.prio})
		time.Sleep(5 * time.Millisecond)
	}
	start(t, q)
	waitFor(t, "four jobs", func() bool { mu.Lock(); defer mu.Unlock(); return len(order) == 4 })
	if want := []string{"user", "upload", "import-1", "import-2"}; !slices.Equal(order, want) {
		t.Errorf("order = %v, want %v", order, want)
	}
}

func TestFailedJobIsRetriedWithBackoffThenFails(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	var calls atomic.Int32
	failed := make(chan string, 1)
	q.Register("flaky", func(context.Context, jobs.Job) error { calls.Add(1); return errors.New("boom") }, jobs.KindOptions{MaxAttempts: 3})
	q.OnFailed("flaky", func(_ context.Context, j jobs.Job, err error) { failed <- fmt.Sprintf("%d %v", j.Attempt, err) })
	id := enqueue(t, q, jobs.EnqueueParams{Kind: "flaky"})
	start(t, q)
	row := waitState(t, st, id, "failed")
	if calls.Load() != 3 || row.Attempt != 3 || row.LastError != "boom" {
		t.Errorf("calls = %d, row = %+v", calls.Load(), row)
	}
	if got := recv(t, failed); got != "3 boom" {
		t.Errorf("OnFailed got %q", got)
	}
}

func TestRetryAfterReschedulesAndConsumesAnAttempt(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	q.Register("limited", func(context.Context, jobs.Job) error {
		return jobs.RetryAfter(time.Hour, errors.New("rate limited"))
	}, jobs.KindOptions{})
	id := enqueue(t, q, jobs.EnqueueParams{Kind: "limited"})
	start(t, q)
	var row db.GetJobRow
	waitFor(t, "the retry", func() bool { row = job(t, st, id); return row.State == "queued" && row.Attempt == 1 })
	if d := time.Until(row.RunAt); d < 59*time.Minute || d > 61*time.Minute || row.LastError != "rate limited" {
		t.Errorf("run_at in %v, last_error %q", d, row.LastError)
	}
}

func TestParkDoesNotConsumeAttemptsUntilRelease(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	var calls atomic.Int32
	attempts := make(chan int, 2)
	q.Register("vision", func(_ context.Context, j jobs.Job) error {
		attempts <- j.Attempt
		if calls.Add(1) == 1 {
			return jobs.Park("model:vision")
		}
		return nil
	}, jobs.KindOptions{MaxAttempts: 1})
	id := enqueue(t, q, jobs.EnqueueParams{Kind: "vision"})
	start(t, q)
	if row := waitState(t, st, id, "parked"); row.Attempt != 0 || row.ParkReason != "model:vision" {
		t.Errorf("parked row = %+v", row)
	}
	ctx := context.Background()
	if n, err := q.Release(ctx, "model:chat"); err != nil || n != 0 {
		t.Errorf("Release(model:chat) = %d, %v", n, err)
	}
	if n, err := q.Release(ctx, "model:vision"); err != nil || n != 1 {
		t.Errorf("Release(model:vision) = %d, %v", n, err)
	}
	waitState(t, st, id, "done")
	if first, second := recv(t, attempts), recv(t, attempts); first != 1 || second != 1 {
		t.Errorf("attempts = %d, %d: parking must not consume one", first, second)
	}
}

func TestEnqueueWhileParkedKeepsTheJobParked(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	q.Register("k", func(context.Context, jobs.Job) error { return jobs.Park("nomodel:asr") }, jobs.KindOptions{})
	id := enqueue(t, q, jobs.EnqueueParams{Kind: "k", UniqueKey: "n1"})
	start(t, q)
	waitState(t, st, id, "parked")
	if again := enqueue(t, q, jobs.EnqueueParams{Kind: "k", UniqueKey: "n1"}); again != id || job(t, st, id).State != "parked" {
		t.Errorf("enqueue while parked: id %s (want %s), state %s", again, id, job(t, st, id).State)
	}
}

func TestTimeoutIsAFailedAttempt(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	q.Register("slow", func(ctx context.Context, _ jobs.Job) error { <-ctx.Done(); return ctx.Err() },
		jobs.KindOptions{Timeout: 100 * time.Millisecond, MaxAttempts: 1})
	id := enqueue(t, q, jobs.EnqueueParams{Kind: "slow"})
	start(t, q)
	if row := waitState(t, st, id, "failed"); !strings.Contains(row.LastError, "deadline exceeded") {
		t.Errorf("last_error = %q", row.LastError)
	}
}

func TestShutdownRequeuesWithoutConsumingTheAttempt(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	running := make(chan struct{})
	q.Register("long", func(ctx context.Context, _ jobs.Job) error { close(running); <-ctx.Done(); return ctx.Err() }, jobs.KindOptions{})
	id := enqueue(t, q, jobs.EnqueueParams{Kind: "long"})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- q.Run(ctx) }()
	recv(t, running)
	cancel()
	if err := recv(t, done); err != nil {
		t.Fatalf("Run = %v, want nil on shutdown", err)
	}
	if row := job(t, st, id); row.State != "queued" || row.Attempt != 0 || row.LockedBy != "" {
		t.Errorf("after shutdown: %+v", row)
	}
}

func TestPanicIsAFailedAttemptAndTheQueueGoesOn(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	q.Register("bad", func(context.Context, jobs.Job) error { panic("kaboom") }, jobs.KindOptions{MaxAttempts: 1})
	q.Register("good", func(context.Context, jobs.Job) error { return nil }, jobs.KindOptions{})
	bad := enqueue(t, q, jobs.EnqueueParams{Kind: "bad"})
	start(t, q)
	if row := waitState(t, st, bad, "failed"); !strings.Contains(row.LastError, "panic: kaboom") {
		t.Errorf("last_error = %q", row.LastError)
	}
	waitState(t, st, enqueue(t, q, jobs.EnqueueParams{Kind: "good"}), "done")
}

func TestConcurrencyLimitPerKind(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	var cur, peak atomic.Int32
	q.Register("c", func(context.Context, jobs.Job) error {
		n := cur.Add(1)
		for p := peak.Load(); n > p && !peak.CompareAndSwap(p, n); p = peak.Load() {
		}
		time.Sleep(100 * time.Millisecond)
		cur.Add(-1)
		return nil
	}, jobs.KindOptions{Concurrency: 2})
	var ids []uuid.UUID
	for range 6 {
		ids = append(ids, enqueue(t, q, jobs.EnqueueParams{Kind: "c"}))
	}
	start(t, q)
	for _, id := range ids {
		waitState(t, st, id, "done")
	}
	if peak.Load() != 2 {
		t.Errorf("peak concurrency = %d, want 2", peak.Load())
	}
}

func TestTwoQueuesNeverRunTheSameJob(t *testing.T) {
	st, dsn := newStore(t)
	var seen sync.Map
	var total atomic.Int32
	h := func(_ context.Context, j jobs.Job) error {
		if _, dup := seen.LoadOrStore(j.ID, true); dup {
			t.Errorf("job %s ran twice", j.ID)
		}
		total.Add(1)
		return nil
	}
	a, b := jobs.New(st, dsn, fastOptions()), jobs.New(st, dsn, fastOptions())
	a.Register("x", h, jobs.KindOptions{Concurrency: 4})
	b.Register("x", h, jobs.KindOptions{Concurrency: 4})
	for range 200 {
		enqueue(t, a, jobs.EnqueueParams{Kind: "x"})
	}
	start(t, a)
	start(t, b)
	waitFor(t, "200 jobs", func() bool { return total.Load() == 200 })
}

func TestUnregisteredKindStaysQueued(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	q.Register("known", func(context.Context, jobs.Job) error { return nil }, jobs.KindOptions{})
	id := enqueue(t, q, jobs.EnqueueParams{Kind: "unknown"})
	start(t, q)
	time.Sleep(300 * time.Millisecond)
	if row := job(t, st, id); row.State != "queued" {
		t.Errorf("state = %s", row.State)
	}
}
