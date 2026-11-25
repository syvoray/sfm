// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

// A user keeps their newest poolsPerUser pools: their next one evicts their own oldest, never the
// pools of other users.
func TestPoolStoreBoundsEachUser(t *testing.T) {
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	s := newPoolStore(func() time.Time { return now })
	alice, bob := uuid.New(), uuid.New()
	s.Put("bob", &pool{user: bob})
	const extra = 5
	for i := range poolsPerUser + extra {
		s.Put("alice-"+strconv.Itoa(i), &pool{user: alice})
	}
	if _, ok := s.Get("bob"); !ok {
		t.Error("another user's searches evicted bob's pool")
	}
	for i := range poolsPerUser + extra {
		if _, ok := s.Get("alice-" + strconv.Itoa(i)); ok != (i >= extra) {
			t.Errorf("alice's pool %d kept = %v; want her newest %d only", i, ok, poolsPerUser)
		}
	}
}

// All pools together stay within poolBytes, estimated from their texts: the oldest go first.
func TestPoolStoreBoundsTheBytes(t *testing.T) {
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	s := newPoolStore(func() time.Time { return now })
	text := strings.Repeat("x", 1<<20) // one string for every pool: the test itself stays small
	n := poolBytes>>20 + 10
	for i := range n {
		s.Put(strconv.Itoa(i), &pool{user: uuid.New(), hits: []Hit{{Matches: []Match{{Text: text}}}}})
	}
	kept := 0
	for i := range n {
		if _, ok := s.Get(strconv.Itoa(i)); ok {
			kept++
		}
	}
	_, newest := s.Get(strconv.Itoa(n - 1))
	_, oldest := s.Get("0")
	if kept == 0 || kept >= n || kept*(1<<20) > poolBytes || !newest || oldest {
		t.Errorf("%d of %d pools of 1 MiB kept (newest %v, oldest %v); want at most %d MiB, the oldest out", kept, n, newest, oldest, poolBytes>>20)
	}
}

// At most poolCount pools are kept, and none past poolTTL.
func TestPoolStoreBoundsTheCountAndTheAge(t *testing.T) {
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	s := newPoolStore(func() time.Time { return now })
	for i := range poolCount + 1 {
		s.Put(strconv.Itoa(i), &pool{user: uuid.New()})
	}
	if _, ok := s.Get("0"); ok {
		t.Errorf("%d pools kept; want at most %d", poolCount+1, poolCount)
	}
	if _, ok := s.Get("1"); !ok {
		t.Error("pool 1 must still be there")
	}
	now = now.Add(poolTTL)
	if _, ok := s.Get("1"); ok {
		t.Error("a pool past its TTL must be gone")
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Go(func() {
			s.Put("c"+strconv.Itoa(i), &pool{user: uuid.New()})
			s.Get("c" + strconv.Itoa(i))
		})
	}
	wg.Wait()
}
