// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package cli

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"
)

type fakePurger struct {
	mu      sync.Mutex
	batches []int // what successive calls return
	cutoffs []time.Time
	keeps   []int
	limits  []int
}

func (f *fakePurger) next() int {
	n := f.batches[0]
	f.batches = f.batches[1:]
	return n
}

func (f *fakePurger) PurgeExpired(_ context.Context, cutoff time.Time, limit int) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cutoffs, f.limits = append(f.cutoffs, cutoff), append(f.limits, limit)
	return f.next(), nil
}

func (f *fakePurger) PruneVersions(_ context.Context, keep, limit int) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keeps, f.limits = append(f.keeps, keep), append(f.limits, limit)
	return f.next(), nil
}

func TestPurgeTrashLoopsUntilABatchIsShort(t *testing.T) {
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	f := &fakePurger{batches: []int{500, 500, 3}}
	if err := purgeTrash(f, 720*time.Hour, func() time.Time { return now })(context.Background()); err != nil {
		t.Fatal(err)
	}
	want := now.Add(-720 * time.Hour)
	if len(f.cutoffs) != 3 || f.cutoffs[0] != want || f.cutoffs[2] != want || !slices.Equal(f.limits, []int{500, 500, 500}) {
		t.Errorf("cutoffs %v, limits %v", f.cutoffs, f.limits)
	}
}

func TestPruneVersionsUsesTheConfiguredKeep(t *testing.T) {
	f := &fakePurger{batches: []int{2}}
	if err := pruneVersions(f, 10)(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.keeps, []int{10}) || !slices.Equal(f.limits, []int{500}) {
		t.Errorf("keeps %v, limits %v", f.keeps, f.limits)
	}
}
