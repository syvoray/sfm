// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package jobs is the background job queue: a PostgreSQL table claimed with FOR UPDATE SKIP
// LOCKED, with priorities, retries with backoff, parking until a resource comes back, and
// periodic tasks shared by every worker (contract §4.8).
package jobs

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/google/uuid"
)

// Priorities: a job of higher priority runs first.
const (
	PriorityInteractive = 100 // a user is waiting
	PriorityNormal      = 50  // fresh uploads
	PriorityBackfill    = 10  // import, mass re-analysis, reindex
)

// Job is one claimed attempt of a job.
type Job struct {
	ID      uuid.UUID
	Kind    string
	Payload json.RawMessage
	Attempt int // 1 on the first run
	NodeID  *uuid.UUID
}

// Handler does the work of a job. Returning nil finishes it; Park parks it; RetryAfter and any
// other error spend the attempt.
type Handler func(ctx context.Context, job Job) error

type parkError struct{ reason string }

func (e parkError) Error() string { return "parked: " + e.reason }

// Park returns the job to the queue as parked under reason, without spending the attempt, until
// Release(reason) (a model came back, a configuration changed).
func Park(reason string) error { return parkError{reason: reason} }

type retryError struct {
	after time.Duration
	cause error
}

func (e retryError) Error() string {
	if e.cause == nil {
		return "retry after " + e.after.String()
	}
	return e.cause.Error()
}

func (e retryError) Unwrap() error { return e.cause }

// RetryAfter spends the attempt and runs the job again after d instead of the backoff (a rate
// limit that says when).
func RetryAfter(d time.Duration, cause error) error { return retryError{after: d, cause: cause} }

// KindOptions tune one kind of job.
type KindOptions struct {
	Concurrency int           // parallel jobs of this kind per process; default 1
	Timeout     time.Duration // per attempt; default 5m
	MaxAttempts int           // default 5
}

// EnqueueParams describe a job to enqueue.
type EnqueueParams struct {
	Kind      string
	Payload   any       // JSON-encoded; nil is {}
	Priority  int       // one of the Priority constants; 0 means PriorityNormal
	RunAt     time.Time // zero means now
	UniqueKey string    // at most one queued or parked job per (Kind, UniqueKey); enqueueing again moves RunAt and keeps the higher priority
	NodeID    *uuid.UUID
}

// Options tune a Queue. Zero values take the defaults.
type Options struct {
	WorkerID      string        // default "<hostname>-<pid>-<8 random hex>"
	PollInterval  time.Duration // fallback when no notification arrives; default 5s
	Heartbeat     time.Duration // default 10s (Task 4)
	StaleAfter    time.Duration // running job without heartbeat for this long is reclaimed; default 1m (Task 4)
	BackoffBase   time.Duration // delay after the first failed attempt, doubled per attempt; default 10s
	BackoffMax    time.Duration // default 1h
	ShutdownGrace time.Duration // how long Run waits for handlers once ctx is done; default 15s
	KeepDone      time.Duration // finished jobs are deleted after this; default 24h (Task 5)
	KeepFailed    time.Duration // default 168h (Task 5)
	Logger        *slog.Logger  // default slog.Default()
}

type priorityKey struct{}

// WithPriority sets the priority that follow-up jobs enqueued with ctx should use; Run puts the
// running job's priority in every handler's ctx.
func WithPriority(ctx context.Context, priority int) context.Context {
	return context.WithValue(ctx, priorityKey{}, priority)
}

// PriorityFrom reads the priority WithPriority set, or fallback.
func PriorityFrom(ctx context.Context, fallback int) int {
	if p, ok := ctx.Value(priorityKey{}).(int); ok {
		return p
	}
	return fallback
}
