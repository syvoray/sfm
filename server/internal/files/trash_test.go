// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package files_test

import (
	"io"
	"slices"
	"sort"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/changes"
)

func TestTrashAndRestoreSubtree(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "Docs")
	a, _ := f.put(t, f.alice, docs, "a.txt", "a", "")
	head := f.head(t)

	if err := f.svc.Trash(f.ctx, f.alice, docs); err != nil {
		t.Fatal(err)
	}
	if n, _ := f.svc.Node(f.ctx, a.ID); n.TrashedAt == nil {
		t.Error("a.txt must go to the trash with its folder")
	}
	want := []string{op(changes.NodeTrashed, docs), op(changes.NodeTrashed, a.ID)}
	got := f.opsAfter(t, head)
	sort.Strings(got)
	sort.Strings(want)
	if !slices.Equal(got, want) {
		t.Errorf("change log = %v, want %v (one entry per trashed node)", got, want)
	}

	f.folder(t, f.alice, f.aliceRoot, "docs") // the name is free while the old one is in the trash
	r, err := f.svc.Restore(f.ctx, f.alice, docs)
	if err != nil || r.Name != "Docs (2)" || *r.ParentID != f.aliceRoot || r.TrashedAt != nil {
		t.Fatalf("Restore over a reused name = %+v, %v; want Docs (2)", r, err)
	}
	if n, _ := f.svc.Node(f.ctx, a.ID); n.TrashedAt != nil {
		t.Error("a.txt must come back with its folder")
	}

	if _, err := f.svc.Restore(f.ctx, f.alice, docs); codeOf(err) != "not_trashed" {
		t.Errorf("restore a live node: %v", err)
	}
	if err := f.svc.Trash(f.ctx, f.alice, f.aliceRoot); codeOf(err) != "cannot_modify_root" {
		t.Errorf("trash the root: %v", err)
	}
	if err := f.svc.Trash(f.ctx, f.bob, docs); kindOf(err) != apperr.NotFound {
		t.Errorf("bob trashes alice's folder: %v", err)
	}
}

func TestRestoreIntoRootWhenTheFolderIsStillTrashed(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "Docs")
	a, _ := f.put(t, f.alice, docs, "a.txt", "a", "")
	b, _ := f.put(t, f.alice, docs, "b.txt", "b", "")
	if err := f.svc.Trash(f.ctx, f.alice, a.ID); err != nil { // a goes first, on its own
		t.Fatal(err)
	}
	if err := f.svc.Trash(f.ctx, f.alice, docs); err != nil { // then the folder, taking b with it
		t.Fatal(err)
	}
	if _, err := f.svc.Restore(f.ctx, f.alice, b.ID); codeOf(err) != "trashed_with_parent" {
		t.Errorf("restore b alone: %v, want trashed_with_parent", err)
	}
	r, err := f.svc.Restore(f.ctx, f.alice, a.ID)
	if err != nil || *r.ParentID != f.aliceRoot || r.Name != "a.txt" {
		t.Fatalf("restore a while Docs is in the trash = %+v, %v; want it in the root", r, err)
	}
	if _, err := f.svc.Restore(f.ctx, f.alice, docs); err != nil {
		t.Fatal(err)
	}
	if n, _ := f.svc.Node(f.ctx, b.ID); n.TrashedAt != nil {
		t.Error("b must come back with Docs")
	}
	if n, _ := f.svc.Node(f.ctx, a.ID); *n.ParentID != f.aliceRoot {
		t.Error("a stays where it was restored")
	}
}

func TestPurgeKeepsBlobSharedWithLiveFile(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "Docs")
	dup, dv := f.put(t, f.alice, docs, "copy.txt", "same bytes", "")
	only, ov := f.put(t, f.alice, docs, "only.txt", "only here", "")
	keep, kv := f.put(t, f.alice, f.aliceRoot, "keep.txt", "same bytes", "")
	if dv.BlobSHA256 != kv.BlobSHA256 {
		t.Fatal("equal content must share one blob")
	}
	if err := f.svc.Purge(f.ctx, f.alice, docs); codeOf(err) != "not_trashed" {
		t.Errorf("purge a live folder: %v", err)
	}
	if err := f.svc.Trash(f.ctx, f.alice, docs); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Purge(f.ctx, f.bob, docs); kindOf(err) != apperr.NotFound {
		t.Errorf("bob purges alice's folder: %v", err)
	}
	head := f.head(t)
	if err := f.svc.Purge(f.ctx, f.alice, docs); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Node(f.ctx, dup.ID); kindOf(err) != apperr.NotFound {
		t.Errorf("copy.txt must be gone: %v", err)
	}
	if _, found, _ := f.blobs.Stat(f.ctx, ov.BlobSHA256); found {
		t.Error("content used only by the purged files must be deleted")
	}
	rc, err := f.blobs.Open(f.ctx, kv.BlobSHA256)
	if err != nil {
		t.Fatalf("content shared with keep.txt must stay: %v", err)
	}
	body, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(body) != "same bytes" {
		t.Errorf("keep.txt content = %q", body)
	}
	got := f.opsAfter(t, head)
	sort.Strings(got)
	want := []string{op(changes.NodePurged, docs), op(changes.NodePurged, dup.ID), op(changes.NodePurged, only.ID)}
	sort.Strings(want)
	if !slices.Equal(got, want) {
		t.Errorf("change log = %v, want %v", got, want)
	}
	if err := f.svc.Purge(f.ctx, f.alice, keep.ID); codeOf(err) != "not_trashed" {
		t.Errorf("purge a live file: %v", err)
	}
}

func TestPurgeExpired(t *testing.T) {
	f := newFixture(t)
	old := f.folder(t, f.alice, f.aliceRoot, "Old")
	f.put(t, f.alice, old, "1.txt", "1", "")
	f.put(t, f.alice, old, "2.txt", "2", "")
	lone, _ := f.put(t, f.alice, f.aliceRoot, "lone.txt", "lone", "")
	if err := f.svc.Trash(f.ctx, f.alice, old); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Trash(f.ctx, f.alice, lone.ID); err != nil {
		t.Fatal(err)
	}
	// Nothing was trashed more than an hour ago.
	if n, err := f.svc.PurgeExpired(f.ctx, time.Now().Add(-time.Hour), 10); err != nil || n != 0 {
		t.Errorf("PurgeExpired(an hour ago) = %d, %v; want 0", n, err)
	}
	// One trash root per call: the folder goes first (it was trashed first), with its two files.
	if n, err := f.svc.PurgeExpired(f.ctx, time.Now().Add(time.Hour), 1); err != nil || n != 3 {
		t.Errorf("first call = %d, %v; want the 3 nodes of Old", n, err)
	}
	if n, err := f.svc.PurgeExpired(f.ctx, time.Now().Add(time.Hour), 10); err != nil || n != 1 {
		t.Errorf("second call = %d, %v; want lone.txt", n, err)
	}
	if n, err := f.svc.PurgeExpired(f.ctx, time.Now().Add(time.Hour), 10); err != nil || n != 0 {
		t.Errorf("third call = %d, %v; want 0", n, err)
	}
}
