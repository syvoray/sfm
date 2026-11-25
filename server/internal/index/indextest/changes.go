// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package indextest

import (
	"context"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// FakeChanges is an in-memory index.ChangeLog; seqs start at 1.
type FakeChanges struct {
	mu      sync.Mutex
	entries []changes.Entry
}

var _ index.ChangeLog = (*FakeChanges)(nil)

// NewFakeChanges returns an empty log.
func NewFakeChanges() *FakeChanges { return &FakeChanges{} }

// Append adds an entry and returns its seq.
func (c *FakeChanges) Append(space, node uuid.UUID, op changes.Op) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	seq := int64(len(c.entries) + 1)
	c.entries = append(c.entries, changes.Entry{Seq: seq, SpaceID: space, NodeID: node, Op: op, At: time.Now()})
	return seq
}

// ReadAfter returns up to limit entries after afterSeq, in order.
func (c *FakeChanges) ReadAfter(_ context.Context, _ db.DBTX, afterSeq int64, limit int) ([]changes.Entry, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []changes.Entry
	for _, e := range c.entries {
		if e.Seq > afterSeq && len(out) < limit {
			out = append(out, e)
		}
	}
	return out, nil
}

// Head is the last seq, 0 when the log is empty.
func (c *FakeChanges) Head(context.Context, db.DBTX) (int64, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return int64(len(c.entries)), nil
}
