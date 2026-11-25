// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package indextest_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/index/indextest"
)

func TestFakeSourceDerivesLocationFromFolders(t *testing.T) {
	ctx := context.Background()
	s := indextest.NewFakeSource()
	space, root, a, f := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	s.Put(index.FileDoc{NodeID: root, SpaceID: space, Folder: true})
	s.Put(index.FileDoc{NodeID: a, SpaceID: space, Folder: true, ParentID: root, Name: "A"})
	s.Put(index.FileDoc{NodeID: f, SpaceID: space, ParentID: a, Name: "f.txt"})
	d, err := s.FileDoc(ctx, f)
	if err != nil || d.Path != "/A/f.txt" || !slices.Equal(d.Ancestors, []uuid.UUID{root, a}) {
		t.Fatalf("doc = %+v, %v", d, err)
	}
	folder := s.Get(a)
	folder.Name = "Renamed"
	folder.TrashedAt = ptr(time.Now())
	s.Put(folder)
	if d, _ = s.FileDoc(ctx, f); d.Path != "/Renamed/f.txt" || !d.Trashed {
		t.Errorf("after renaming and trashing A: %+v", d)
	}
	sub, _ := s.Subtree(ctx, root)
	if len(sub) != 1 || sub[0].NodeID != f || !slices.Equal(sub[0].RelIDs, []uuid.UUID{a}) ||
		!slices.Equal(sub[0].RelNames, []string{"Renamed", "f.txt"}) || !sub[0].Trashed {
		t.Errorf("subtree = %+v", sub)
	}
	s.Remove(f)
	if _, err := s.FileDoc(ctx, f); !errors.Is(err, index.ErrGone) {
		t.Errorf("removed node: %v", err)
	}
}

func ptr[T any](v T) *T { return &v }
