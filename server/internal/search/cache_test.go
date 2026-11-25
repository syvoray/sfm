// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"strconv"
	"sync"
	"testing"
	"time"
)

func TestTTLCache(t *testing.T) {
	now := time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)
	c := newTTLCache[string, int](2, time.Minute, func() time.Time { return now })
	c.Put("a", 1)
	c.Put("b", 2)
	if v, ok := c.Get("a"); !ok || v != 1 {
		t.Errorf("a = %v, %v", v, ok)
	}
	c.Put("c", 3) // full: the oldest entry goes
	if _, ok := c.Get("a"); ok {
		t.Error("a must have been evicted")
	}
	now = now.Add(2 * time.Minute)
	if _, ok := c.Get("b"); ok {
		t.Error("b must have expired")
	}
	var wg sync.WaitGroup
	for i := range 8 {
		wg.Add(1)
		go func() { defer wg.Done(); c.Put(strconv.Itoa(i), i); c.Get(strconv.Itoa(i)) }()
	}
	wg.Wait()
}
