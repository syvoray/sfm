// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package indextest holds the stand-ins the tests of index and search share: an in-memory
// index.Source and the nodes tables of P02 with only the columns the index reads.
package indextest

import (
	"bytes"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/pipeline"
)

// FakeSource is an in-memory index.Source, safe for concurrent use. Like files.Location, it
// derives a node's Path, Ancestors and Trashed from its stored parent folder when there is one.
type FakeSource struct {
	mu   sync.Mutex
	docs map[uuid.UUID]index.FileDoc
	fail map[uuid.UUID]error
}

var _ index.Source = (*FakeSource)(nil)

// NewFakeSource returns an empty source.
func NewFakeSource() *FakeSource {
	return &FakeSource{docs: map[uuid.UUID]index.FileDoc{}, fail: map[uuid.UUID]error{}}
}

// Put stores a file or (d.Folder) a folder, replacing the one with its id.
func (s *FakeSource) Put(d index.FileDoc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.docs[d.NodeID] = d
}

// Get returns the stored document, for a test to change and Put back.
func (s *FakeSource) Get(id uuid.UUID) index.FileDoc {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.docs[id]
}

// Remove deletes a node.
func (s *FakeSource) Remove(id uuid.UUID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.docs, id)
}

// FailFor makes FileDoc return err for that node; nil clears it.
func (s *FakeSource) FailFor(id uuid.UUID, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		delete(s.fail, id)
		return
	}
	s.fail[id] = err
}

// FileDoc returns the stored document with its location derived from the stored folders.
func (s *FakeSource) FileDoc(_ context.Context, nodeID uuid.UUID) (index.FileDoc, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.fail[nodeID]; err != nil {
		return index.FileDoc{}, err
	}
	d, ok := s.docs[nodeID]
	if !ok {
		return index.FileDoc{}, fmt.Errorf("indextest: node %s: %w", nodeID, index.ErrGone)
	}
	return s.located(d), nil
}

// located derives Path, Ancestors and Trashed when d's parent folder is stored. The caller holds mu.
func (s *FakeSource) located(d index.FileDoc) index.FileDoc {
	chain := s.folders(d.ParentID) // from the parent up to the root
	if len(chain) == 0 {
		return d
	}
	d.Trashed = d.Trashed || d.TrashedAt != nil
	var names []string
	ancestors := make([]uuid.UUID, 0, len(chain))
	for i := len(chain) - 1; i >= 0; i-- {
		f := chain[i]
		ancestors = append(ancestors, f.NodeID)
		if f.ParentID != uuid.Nil { // the space root has no name in a path
			names = append(names, f.Name)
		}
		d.Trashed = d.Trashed || f.TrashedAt != nil || f.Trashed
	}
	d.Ancestors, d.Path = ancestors, "/"+strings.Join(append(names, d.Name), "/")
	return d
}

// folders is the chain of stored folders from id up to the root. The caller holds mu.
func (s *FakeSource) folders(id uuid.UUID) []index.FileDoc {
	var chain []index.FileDoc
	seen := map[uuid.UUID]bool{}
	for id != uuid.Nil && !seen[id] {
		f, ok := s.docs[id]
		if !ok || !f.Folder {
			break
		}
		seen[id] = true
		chain = append(chain, f)
		id = f.ParentID
	}
	return chain
}

// Subtree returns the files below folderID, in id order.
func (s *FakeSource) Subtree(_ context.Context, folderID uuid.UUID) ([]index.SubtreeFile, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []index.SubtreeFile
	for _, d := range s.docs {
		if d.Folder {
			continue
		}
		chain := s.folders(d.ParentID) // parent first
		at := slices.IndexFunc(chain, func(f index.FileDoc) bool { return f.NodeID == folderID })
		if at < 0 {
			continue
		}
		sf := index.SubtreeFile{NodeID: d.NodeID, RelIDs: []uuid.UUID{}, Trashed: d.Trashed || d.TrashedAt != nil}
		for i := at - 1; i >= 0; i-- { // strictly below the folder, top down
			sf.RelIDs = append(sf.RelIDs, chain[i].NodeID)
			sf.RelNames = append(sf.RelNames, chain[i].Name)
			sf.Trashed = sf.Trashed || chain[i].TrashedAt != nil || chain[i].Trashed
		}
		sf.RelNames = append(sf.RelNames, d.Name)
		out = append(out, sf)
	}
	slices.SortFunc(out, func(a, b index.SubtreeFile) int { return bytes.Compare(a.NodeID[:], b.NodeID[:]) })
	return out, nil
}

// FileNodesAfter returns the files with an id above after, in id order.
func (s *FakeSource) FileNodesAfter(_ context.Context, after uuid.UUID, limit int) ([]uuid.UUID, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var ids []uuid.UUID
	for id, d := range s.docs {
		if !d.Folder && bytes.Compare(id[:], after[:]) > 0 {
			ids = append(ids, id)
		}
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return bytes.Compare(a[:], b[:]) })
	if len(ids) > limit {
		ids = ids[:limit]
	}
	return ids, nil
}

// CountFileNodes counts the files.
func (s *FakeSource) CountFileNodes(context.Context) (int64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var n int64
	for _, d := range s.docs {
		if !d.Folder {
			n++
		}
	}
	return n, nil
}

// ExistingNodes reports which of ids are stored.
func (s *FakeSource) ExistingNodes(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	m := map[uuid.UUID]bool{}
	for _, id := range ids {
		if _, ok := s.docs[id]; ok {
			m[id] = true
		}
	}
	return m, nil
}

// ChunksByIDs returns the stored chunks with those ids.
func (s *FakeSource) ChunksByIDs(_ context.Context, ids []uuid.UUID) ([]pipeline.Chunk, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []pipeline.Chunk
	for _, d := range s.docs {
		for _, c := range d.Chunks {
			if slices.Contains(ids, c.ID) {
				out = append(out, c)
			}
		}
	}
	return out, nil
}
