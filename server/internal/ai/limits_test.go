// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai

import (
	"context"
	"errors"
	"net"
	"net/url"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestConcurrencyIsCapped(t *testing.T) {
	g := newGate(2, 0)
	var inflight, peak atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			release, err := g.acquire(context.Background(), false)
			if err != nil {
				t.Error(err)
				return
			}
			n := inflight.Add(1)
			for {
				p := peak.Load()
				if n <= p || peak.CompareAndSwap(p, n) {
					break
				}
			}
			time.Sleep(20 * time.Millisecond)
			inflight.Add(-1)
			release()
		}()
	}
	wg.Wait()
	if peak.Load() != 2 {
		t.Errorf("peak in flight = %d, want 2", peak.Load())
	}
}

func TestRequestsPerWindow(t *testing.T) {
	g := newGate(0, 2)
	g.window = 200 * time.Millisecond
	start := time.Now()
	for i := 0; i < 3; i++ {
		release, err := g.acquire(context.Background(), false)
		if err != nil {
			t.Fatal(err)
		}
		release()
	}
	if el := time.Since(start); el < 200*time.Millisecond {
		t.Errorf("third request started after %v, want at least the 200ms window", el)
	}
}

func TestInteractiveCallsJumpTheQueue(t *testing.T) {
	g := newGate(1, 0)
	hold, _ := g.acquire(context.Background(), false)
	order := make(chan string, 2)
	go func() {
		r, _ := g.acquire(context.Background(), false)
		order <- "background"
		r()
	}()
	time.Sleep(20 * time.Millisecond)
	go func() {
		r, _ := g.acquire(context.Background(), true)
		order <- "interactive"
		r()
	}()
	time.Sleep(20 * time.Millisecond)
	hold()
	if first := <-order; first != "interactive" {
		t.Errorf("first served = %s, want interactive", first)
	}
	<-order
}

func TestCancelledWaiterDoesNotLeakASlot(t *testing.T) {
	g := newGate(1, 0)
	hold, _ := g.acquire(context.Background(), false)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := g.acquire(ctx, false); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v", err)
	}
	hold()
	ctx2, cancel2 := context.WithTimeout(context.Background(), time.Second)
	defer cancel2()
	r, err := g.acquire(ctx2, false)
	if err != nil {
		t.Fatalf("slot leaked: %v", err)
	}
	r()
}

func TestResizeTakesEffect(t *testing.T) {
	g := newGate(1, 0)
	hold, _ := g.acquire(context.Background(), false)
	got := make(chan struct{})
	go func() {
		r, _ := g.acquire(context.Background(), false)
		close(got)
		r()
	}()
	time.Sleep(20 * time.Millisecond)
	g.resize(2, 0)
	select {
	case <-got:
	case <-time.After(time.Second):
		t.Fatal("raising the limit did not admit the waiter")
	}
	hold()
}

func TestRetryAfterIsHonoured(t *testing.T) {
	g := newGate(4, 0)
	var calls atomic.Int32
	start := time.Now()
	err := retry(context.Background(), g, false, time.Millisecond, func(context.Context) error {
		if calls.Add(1) == 1 {
			return &ProviderError{Status: 429, RetryAfter: 300 * time.Millisecond}
		}
		return nil
	})
	if err != nil || calls.Load() != 2 {
		t.Fatalf("err = %v, calls = %d", err, calls.Load())
	}
	if el := time.Since(start); el < 300*time.Millisecond {
		t.Errorf("retried after %v, want Retry-After 300ms", el)
	}
	g.pauseUntil(time.Now().Add(150 * time.Millisecond))
	s2 := time.Now()
	r, _ := g.acquire(context.Background(), true)
	r()
	if el := time.Since(s2); el < 140*time.Millisecond {
		t.Errorf("acquire during a pause returned after %v", el)
	}
}

func TestRetryStopsBeforeTheDeadline(t *testing.T) {
	g := newGate(1, 0)
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	var calls atomic.Int32
	err := retry(ctx, g, true, time.Millisecond, func(context.Context) error {
		calls.Add(1)
		return &ProviderError{Status: 503, RetryAfter: 5 * time.Second}
	})
	var pe *ProviderError
	if !errors.As(err, &pe) || calls.Load() != 1 {
		t.Errorf("err = %v, calls = %d; want the 503 after one call", err, calls.Load())
	}
}

func TestRetryGivesUpAfterThreeRetriesAndNeverRetriesA400(t *testing.T) {
	g := newGate(1, 0)
	var calls atomic.Int32
	if err := retry(context.Background(), g, true, time.Millisecond, func(context.Context) error {
		calls.Add(1)
		return &ProviderError{Status: 502}
	}); err == nil || calls.Load() != 4 {
		t.Errorf("err = %v, calls = %d; want 4 attempts", err, calls.Load())
	}
	calls.Store(0)
	_ = retry(context.Background(), g, true, time.Millisecond, func(context.Context) error {
		calls.Add(1)
		return &ProviderError{Status: 400}
	})
	if calls.Load() != 1 {
		t.Errorf("a 400 was tried %d times", calls.Load())
	}
}

func TestRetryRetriesTransportErrorsButNotStopped(t *testing.T) {
	g := newGate(1, 0)
	var calls atomic.Int32
	refused := &url.Error{Op: "Post", URL: "http://x", Err: &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}}
	if err := retry(context.Background(), g, false, time.Millisecond, func(context.Context) error {
		if calls.Add(1) < 3 {
			return refused
		}
		return nil
	}); err != nil || calls.Load() != 3 {
		t.Errorf("err = %v, calls = %d", err, calls.Load())
	}
	calls.Store(0)
	err := retry(context.Background(), g, false, time.Millisecond, func(context.Context) error {
		calls.Add(1)
		return stopRetry(&ProviderError{Status: 503})
	})
	var pe *ProviderError
	if !errors.As(err, &pe) || pe.Status != 503 || calls.Load() != 1 {
		t.Errorf("stopRetry: err = %v, calls = %d", err, calls.Load())
	}
}

func TestColdModelGetsTheColdStartTimeout(t *testing.T) {
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	w := newWarmth(5*time.Minute, func() time.Time { return now })
	m := uuid.Must(uuid.NewV7())
	if got := w.timeout(m, time.Minute, 5*time.Minute); got != 5*time.Minute {
		t.Errorf("never answered: %v", got)
	}
	w.touch(m)
	if got := w.timeout(m, time.Minute, 5*time.Minute); got != time.Minute {
		t.Errorf("warm: %v", got)
	}
	now = now.Add(6 * time.Minute)
	if got := w.timeout(m, time.Minute, 5*time.Minute); got != 5*time.Minute {
		t.Errorf("idle again: %v", got)
	}
	if got := w.timeout(m, time.Minute, 0); got != time.Minute {
		t.Errorf("not load-on-demand: %v", got)
	}
	if got := w.timeout(m, 10*time.Minute, 5*time.Minute); got != 10*time.Minute {
		t.Errorf("the longer timeout wins: %v", got)
	}
}

// Calling release twice must not open a second slot.
func TestReleaseTwiceFreesOneSlot(t *testing.T) {
	g := newGate(1, 0)
	r, _ := g.acquire(context.Background(), false)
	r()
	r()
	hold, err := g.acquire(context.Background(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer hold()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := g.acquire(ctx, false); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a second caller got in: %v", err)
	}
}

// A call that panics gives its slot back: a panic in a stream's callback (an adapter, a sink) must
// not leave the connection's slots taken for good, which would hang every role on it.
func TestRetryReleasesTheSlotOfACallThatPanics(t *testing.T) {
	g := newGate(1, 0)
	func() {
		defer func() { _ = recover() }()
		_ = retry(context.Background(), g, true, time.Millisecond, func(context.Context) error { panic("the adapter broke") })
	}()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	release, err := g.acquire(ctx, true)
	if err != nil {
		t.Fatalf("the slot of the call that panicked is still taken: %v", err)
	}
	release()
}
