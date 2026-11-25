// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package files_test

import (
	"context"
	"slices"
	"sort"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/store/db"
)

func TestRenameAndMove(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "Docs")
	archive := f.folder(t, f.alice, f.aliceRoot, "Archive")
	file, _ := f.put(t, f.alice, docs, "a.txt", "a", "")
	f.put(t, f.alice, docs, "b.txt", "b", "")
	head := f.head(t)

	upper := "A.txt" // only the case changes: the node does not clash with itself
	if v, err := f.svc.Update(f.ctx, f.alice, file.ID, &upper, nil); err != nil || v.Name != "A.txt" {
		t.Errorf("case-only rename = %+v, %v", v, err)
	}
	taken := "B.TXT"
	if _, err := f.svc.Update(f.ctx, f.alice, file.ID, &taken, nil); codeOf(err) != "name_conflict" {
		t.Errorf("rename onto a sibling: %v", err)
	}
	if v, err := f.svc.Update(f.ctx, f.alice, file.ID, nil, &archive); err != nil || *v.ParentID != archive {
		t.Errorf("move = %+v, %v", v, err)
	}
	both := "c.txt"
	if v, err := f.svc.Update(f.ctx, f.alice, file.ID, &both, &docs); err != nil || *v.ParentID != docs || v.Name != "c.txt" {
		t.Errorf("move and rename = %+v, %v", v, err)
	}
	want := []string{op(changes.NodeUpdated, file.ID), op(changes.NodeMoved, file.ID), op(changes.NodeMoved, file.ID)}
	if got := f.opsAfter(t, head); !slices.Equal(got, want) {
		t.Errorf("change log = %v, want %v", got, want)
	}

	if _, err := f.svc.Update(f.ctx, f.alice, f.aliceRoot, &both, nil); codeOf(err) != "cannot_modify_root" {
		t.Errorf("rename the root: %v", err)
	}
	if _, err := f.svc.Update(f.ctx, f.alice, file.ID, nil, nil); codeOf(err) != "nothing_to_change" {
		t.Errorf("empty update: %v", err)
	}
	if _, err := f.svc.Update(f.ctx, f.alice, file.ID, nil, &f.bobRoot); kindOf(err) != apperr.NotFound {
		t.Errorf("move into another user's space: %v", err)
	}
	other, _ := f.put(t, f.alice, docs, "d.txt", "d", "")
	if _, err := f.svc.Update(f.ctx, f.alice, file.ID, nil, &other.ID); codeOf(err) != "not_a_folder" {
		t.Errorf("move into a file: %v", err)
	}
	if _, err := f.svc.Update(f.ctx, f.bob, file.ID, &both, nil); kindOf(err) != apperr.NotFound {
		t.Errorf("bob renames alice's file: %v", err)
	}
}

func TestMoveFolderIntoItselfIsRefused(t *testing.T) {
	f := newFixture(t)
	a := f.folder(t, f.alice, f.aliceRoot, "A")
	b := f.folder(t, f.alice, a, "B")
	c := f.folder(t, f.alice, b, "C")
	for _, dest := range []uuid.UUID{a, b, c} {
		if _, err := f.svc.Update(f.ctx, f.alice, a, nil, &dest); codeOf(err) != "move_into_itself" {
			t.Errorf("move A into %v: %v, want move_into_itself", dest, err)
		}
	}
}

func liveNames(t *testing.T, f *fixture, root uuid.UUID) []string {
	t.Helper()
	rows, err := f.st.Queries().ListSubtree(f.ctx, db.ListSubtreeParams{RootID: root, LiveOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range rows {
		names = append(names, r.Name)
	}
	sort.Strings(names)
	return names
}

func TestCopyFileAndFolder(t *testing.T) {
	f := newFixture(t)
	src := f.folder(t, f.alice, f.aliceRoot, "Src")
	sub := f.folder(t, f.alice, src, "Sub")
	a, av := f.put(t, f.alice, src, "a.txt", "aaa", "")
	f.put(t, f.alice, sub, "b.txt", "bbb", "")
	old, _ := f.put(t, f.alice, src, "old.txt", "old", "")
	if err := f.svc.Trash(f.ctx, f.alice, old.ID); err != nil {
		t.Fatal(err)
	}
	dst := f.folder(t, f.alice, f.aliceRoot, "Dst")
	hooked := 0
	f.svc.OnVersionCreated(func(context.Context, pgx.Tx, files.Node, files.Version) error {
		hooked++
		return nil
	})
	head := f.head(t)

	cp, err := f.svc.Copy(f.ctx, f.alice, src, dst, "", "")
	if err != nil || cp.Name != "Src" || *cp.ParentID != dst || cp.ID == src {
		t.Fatalf("Copy folder = %+v, %v", cp, err)
	}
	if got := liveNames(t, f, cp.ID); !slices.Equal(got, []string{"Src", "Sub", "a.txt", "b.txt"}) {
		t.Errorf("copied tree = %v; trashed content must not be copied", got)
	}
	if hooked != 2 {
		t.Errorf("OnVersionCreated ran %d times, want 2 (one per copied file)", hooked)
	}
	if got := f.opsAfter(t, head); len(got) != 4 {
		t.Errorf("change log = %v, want four node_created", got)
	}

	fc, err := f.svc.Copy(f.ctx, f.alice, a.ID, src, "", "")
	if err != nil || fc.Name != "a (2).txt" {
		t.Fatalf("copy next to the source = %+v, %v; want a (2).txt", fc, err)
	}
	if cv, _ := f.svc.CurrentVersion(f.ctx, fc.ID); cv.BlobSHA256 != av.BlobSHA256 || cv.VersionNo != 1 {
		t.Errorf("copied version = %+v; want the same content as version 1", cv)
	}
	if named, err := f.svc.Copy(f.ctx, f.alice, a.ID, dst, "renamed.txt", ""); err != nil || named.Name != "renamed.txt" {
		t.Errorf("copy with a new name = %+v, %v", named, err)
	}
	if _, err := f.svc.Copy(f.ctx, f.alice, a.ID, src, "", "fail"); codeOf(err) != "name_conflict" {
		t.Errorf("on_conflict fail: %v", err)
	}
	if _, err := f.svc.Copy(f.ctx, f.alice, a.ID, src, "", "version"); codeOf(err) != "invalid_on_conflict" {
		t.Errorf("on_conflict version is not for copies: %v", err)
	}
	if _, err := f.svc.Copy(f.ctx, f.alice, src, sub, "", ""); codeOf(err) != "copy_into_itself" {
		t.Errorf("copy a folder into itself: %v", err)
	}
	if _, err := f.svc.Copy(f.ctx, f.alice, a.ID, f.bobRoot, "", ""); kindOf(err) != apperr.NotFound {
		t.Errorf("copy into another user's space: %v", err)
	}
	if _, err := f.svc.Copy(f.ctx, f.bob, a.ID, f.bobRoot, "", ""); kindOf(err) != apperr.NotFound {
		t.Errorf("bob copies alice's file: %v", err)
	}
}
