// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/google/uuid"
)

// gate admits the calls to one connection: at most limit in flight and rpm started per sliding
// minute (0 = no limit), nobody while paused after a 429; interactive callers are served before
// background ones. A cancelled waiter leaves the queue without taking a slot.
type gate struct {
	mu          sync.Mutex
	limit, rpm  int
	window      time.Duration // the sliding window of rpm: one minute (tests shorten it)
	inflight    int
	starts      []time.Time // the starts inside the window, oldest first
	paused      time.Time   // nobody starts before this
	interactive []*waiter
	background  []*waiter
	timer       *time.Timer // a dispatch at the end of the pause or of the window
	timerAt     time.Time
}

type waiter struct {
	ready    chan struct{} // closed when admitted
	admitted bool
}

func newGate(limit, rpm int) *gate {
	return &gate{limit: limit, rpm: rpm, window: time.Minute}
}

// acquire waits for a slot; release gives it back and may be called more than once.
func (g *gate) acquire(ctx context.Context, interactive bool) (release func(), err error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	w := &waiter{ready: make(chan struct{})}
	g.mu.Lock()
	if interactive {
		g.interactive = append(g.interactive, w)
	} else {
		g.background = append(g.background, w)
	}
	g.dispatchLocked()
	g.mu.Unlock()
	select {
	case <-w.ready:
		return g.releaser(), nil
	case <-ctx.Done():
		g.mu.Lock()
		if w.admitted { // admitted while the context ended: hand the slot back
			g.inflight--
			g.dispatchLocked()
		} else {
			g.interactive = removeWaiter(g.interactive, w)
			g.background = removeWaiter(g.background, w)
		}
		g.mu.Unlock()
		return nil, ctx.Err()
	}
}

func removeWaiter(queue []*waiter, w *waiter) []*waiter {
	for i, q := range queue {
		if q == w {
			return append(queue[:i:i], queue[i+1:]...)
		}
	}
	return queue
}

func (g *gate) releaser() func() {
	var once sync.Once
	return func() {
		once.Do(func() {
			g.mu.Lock()
			g.inflight--
			g.dispatchLocked()
			g.mu.Unlock()
		})
	}
}

// pauseUntil keeps every caller out until t.
func (g *gate) pauseUntil(t time.Time) {
	g.mu.Lock()
	if t.After(g.paused) {
		g.paused = t
	}
	g.dispatchLocked()
	g.mu.Unlock()
}

// resize changes the limits; waiters a raised limit admits start at once.
func (g *gate) resize(limit, rpm int) {
	g.mu.Lock()
	g.limit, g.rpm = limit, rpm
	g.dispatchLocked()
	g.mu.Unlock()
}

// dispatchLocked admits waiters, interactive first, while there is room, and schedules itself for
// the end of a pause or of a full window.
func (g *gate) dispatchLocked() {
	for len(g.interactive)+len(g.background) > 0 {
		now := time.Now()
		if now.Before(g.paused) {
			g.scheduleLocked(g.paused)
			return
		}
		if g.limit > 0 && g.inflight >= g.limit {
			return // a release dispatches again
		}
		if g.rpm > 0 {
			cut := now.Add(-g.window)
			for len(g.starts) > 0 && !g.starts[0].After(cut) {
				g.starts = g.starts[1:]
			}
			if len(g.starts) >= g.rpm {
				g.scheduleLocked(g.starts[0].Add(g.window))
				return
			}
			g.starts = append(g.starts, now)
		}
		var w *waiter
		if len(g.interactive) > 0 {
			w, g.interactive = g.interactive[0], g.interactive[1:]
		} else {
			w, g.background = g.background[0], g.background[1:]
		}
		g.inflight++
		w.admitted = true
		close(w.ready)
	}
}

func (g *gate) scheduleLocked(at time.Time) {
	if g.timer != nil && !g.timerAt.After(at) {
		return // an earlier dispatch is coming; it schedules again if it must
	}
	if g.timer != nil {
		g.timer.Stop()
	}
	g.timerAt = at
	g.timer = time.AfterFunc(time.Until(at), func() {
		g.mu.Lock()
		g.timer = nil
		g.dispatchLocked()
		g.mu.Unlock()
	})
}

// maxAttempts and maxRetryAfter bound retry.
const (
	maxAttempts   = 4
	maxRetryAfter = time.Minute
)

// notAdmitted is a call whose context ended while it waited for the connection (its limits, or the
// pause after a 429): the provider was never asked, so it says nothing about the model.
type notAdmitted struct{ err error }

func (n notAdmitted) Error() string {
	return "no free slot of the connection before the call's time ran out: " + n.err.Error()
}
func (n notAdmitted) Unwrap() error { return n.err }

// stopped carries an error retry must return at once.
type stopped struct{ err error }

func (s stopped) Error() string { return s.err.Error() }
func (s stopped) Unwrap() error { return s.err }

// stopRetry makes retry return err at once (ChatStream uses it after the first delta).
func stopRetry(err error) error {
	if err == nil {
		return nil
	}
	return stopped{err: err}
}

// retry runs fn through g, at most 4 times. A retryable *ProviderError or a transport error is tried
// again after base, 2×base and 4×base, or after Retry-After capped at one minute; a 429 also pauses
// g for that long, so every caller of the connection waits. It returns the last error without
// waiting when the wait would pass ctx's deadline, and at once for any other error. A call that ctx
// ends before g admits it the first time returns notAdmitted.
func retry(ctx context.Context, g *gate, interactive bool, base time.Duration, fn func(context.Context) error) error {
	var last error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		release, err := g.acquire(ctx, interactive)
		if err != nil {
			if last != nil {
				return last
			}
			return notAdmitted{err: err}
		}
		last = func() error {
			defer release() // a panic in fn (an adapter, a stream callback) gives the slot back too
			return fn(ctx)
		}()
		if last == nil {
			return nil
		}
		var st stopped
		if errors.As(last, &st) {
			return st.err
		}
		wait, again := retryWait(ctx, last, base, attempt)
		if !again || attempt == maxAttempts-1 {
			return last
		}
		var pe *ProviderError
		if errors.As(last, &pe) && pe.Status == 429 {
			g.pauseUntil(time.Now().Add(wait))
		}
		if deadline, ok := ctx.Deadline(); ok && time.Now().Add(wait).After(deadline) {
			return last
		}
		t := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			t.Stop()
			return last
		case <-t.C:
		}
	}
	return last
}

// retryWait is how long to wait before the next attempt, and whether there is one.
func retryWait(ctx context.Context, err error, base time.Duration, attempt int) (time.Duration, bool) {
	var pe *ProviderError
	if errors.As(err, &pe) {
		if !pe.Retryable() {
			return 0, false
		}
		if pe.RetryAfter > 0 {
			return min(pe.RetryAfter, maxRetryAfter), true
		}
		return base << attempt, true
	}
	if transportFailure(ctx, err) {
		return base << attempt, true
	}
	return 0, false
}

// warmth tells cold models apart: a model that never answered, or not within idle, is cold, and on a
// load-on-demand preset its next call gets the cold-start timeout (spec §9.6).
type warmth struct {
	mu   sync.Mutex
	idle time.Duration
	now  func() time.Time
	last map[uuid.UUID]time.Time
}

func newWarmth(idle time.Duration, now func() time.Time) *warmth {
	return &warmth{idle: idle, now: now, last: map[uuid.UUID]time.Time{}}
}

// timeout is max(normal, coldStart) when the model is cold and coldStart > 0, else normal.
func (w *warmth) timeout(model uuid.UUID, normal, coldStart time.Duration) time.Duration {
	if coldStart <= 0 {
		return normal
	}
	w.mu.Lock()
	last, ok := w.last[model]
	w.mu.Unlock()
	if ok && w.now().Sub(last) <= w.idle {
		return normal
	}
	return max(normal, coldStart)
}

// touch records that the model answered now.
func (w *warmth) touch(model uuid.UUID) {
	w.mu.Lock()
	w.last[model] = w.now()
	w.mu.Unlock()
}
