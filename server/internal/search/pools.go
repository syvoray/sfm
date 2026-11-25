// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"container/list"
	"sync"
	"time"
	"unsafe"

	"github.com/google/uuid"
)

// Bounds of the pools kept for the pages after the first (spec §13.2). A pool lives poolTTL. A user
// keeps at most poolsPerUser pools, so that one user's searches never evict the others' cursors, and
// all of them together at most poolCount pools and poolBytes estimated bytes (pool.size).
const (
	poolTTL      = 10 * time.Minute
	poolCount    = 1000
	poolsPerUser = 20
	poolBytes    = 64 << 20
)

// poolStore keeps the pools by id. It is safe for concurrent use.
type poolStore struct {
	mu    sync.Mutex
	now   func() time.Time
	order *list.List // of *keptPool, oldest first
	byID  map[string]*list.Element
	users map[uuid.UUID]int // pools kept, by user
	bytes int               // estimated bytes of the pools kept
}

type keptPool struct {
	id   string
	pool *pool
	at   time.Time
	size int
}

func newPoolStore(now func() time.Time) *poolStore {
	if now == nil {
		now = time.Now
	}
	return &poolStore{now: now, order: list.New(), byID: map[string]*list.Element{}, users: map[uuid.UUID]int{}}
}

// Get returns a pool that has not expired.
func (s *poolStore) Get(id string) (*pool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.byID[id]
	if !ok {
		return nil, false
	}
	if k := e.Value.(*keptPool); s.now().Sub(k.at) < poolTTL {
		return k.pool, true
	}
	s.remove(e)
	return nil, false
}

// Put keeps a pool. It first drops the expired pools, then the user's oldest when the user already
// has poolsPerUser, then the oldest of all while the store would pass poolCount or poolBytes.
func (s *poolStore) Put(id string, p *pool) {
	size := p.size()
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if e, ok := s.byID[id]; ok {
		s.remove(e)
	}
	for e := s.order.Front(); e != nil && now.Sub(e.Value.(*keptPool).at) >= poolTTL; e = s.order.Front() {
		s.remove(e)
	}
	if s.users[p.user] >= poolsPerUser {
		for e := s.order.Front(); e != nil; e = e.Next() {
			if e.Value.(*keptPool).pool.user == p.user {
				s.remove(e)
				break
			}
		}
	}
	for s.order.Len() > 0 && (s.order.Len() >= poolCount || s.bytes+size > poolBytes) {
		s.remove(s.order.Front())
	}
	s.byID[id] = s.order.PushBack(&keptPool{id: id, pool: p, at: now, size: size})
	s.users[p.user]++
	s.bytes += size
}

// remove forgets a kept pool.
func (s *poolStore) remove(e *list.Element) {
	k := s.order.Remove(e).(*keptPool)
	delete(s.byID, k.id)
	if s.users[k.pool.user]--; s.users[k.pool.user] <= 0 {
		delete(s.users, k.pool.user)
	}
	s.bytes -= k.size
}

// size estimates the bytes a pool holds: its structs, its strings and the slices behind them.
func (p *pool) size() int {
	n := int(unsafe.Sizeof(*p)) + filtersSize(p.applied) + filtersSize(p.inferred) + len(p.degraded)*int(unsafe.Sizeof(Degraded{}))
	for _, h := range p.hits {
		n += int(unsafe.Sizeof(h))
		for _, m := range h.Matches {
			n += int(unsafe.Sizeof(m)) + len(m.Kind) + len(m.Text)
		}
	}
	return n
}

// filtersSize estimates the bytes of the strings of filters.
func filtersSize(f Filters) int {
	n := len(f.Language)
	for _, values := range [][]string{f.MediaKinds, f.Categories, f.Tags, f.MIME} {
		for _, s := range values {
			n += int(unsafe.Sizeof(s)) + len(s)
		}
	}
	return n
}
