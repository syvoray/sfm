// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"container/list"
	"sync"
	"time"
)

// ttlCache keeps at most size entries for ttl each; when full, the oldest entry goes. It is safe
// for concurrent use.
type ttlCache[K comparable, V any] struct {
	mu    sync.Mutex
	size  int
	ttl   time.Duration
	now   func() time.Time
	order *list.List // of K, oldest first
	items map[K]cacheItem[V]
}

type cacheItem[V any] struct {
	value V
	at    time.Time
	elem  *list.Element
}

func newTTLCache[K comparable, V any](size int, ttl time.Duration, now func() time.Time) *ttlCache[K, V] {
	if now == nil {
		now = time.Now
	}
	return &ttlCache[K, V]{size: size, ttl: ttl, now: now, order: list.New(), items: map[K]cacheItem[V]{}}
}

// Get returns a value that has not expired.
func (c *ttlCache[K, V]) Get(k K) (V, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	it, ok := c.items[k]
	if !ok {
		var zero V
		return zero, false
	}
	if c.now().Sub(it.at) >= c.ttl {
		c.order.Remove(it.elem)
		delete(c.items, k)
		var zero V
		return zero, false
	}
	return it.value, true
}

// Put stores a value, evicting the oldest entry when the cache is full.
func (c *ttlCache[K, V]) Put(k K, v V) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if it, ok := c.items[k]; ok {
		c.order.Remove(it.elem)
	}
	for c.order.Len() >= c.size && c.order.Len() > 0 {
		oldest := c.order.Front()
		c.order.Remove(oldest)
		delete(c.items, oldest.Value.(K))
	}
	c.items[k] = cacheItem[V]{value: v, at: c.now(), elem: c.order.PushBack(k)}
}
