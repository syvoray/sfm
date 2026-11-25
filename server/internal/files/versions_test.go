// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package files_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/store/db"
)

func TestPutFileCreatesVersionOne(t *testing.T) {
	f := newFixture(t)
	var hooked []string
	f.svc.OnVersionCreated(func(_ context.Context, _ pgx.Tx, n files.Node, v files.Version) error {
		hooked = append(hooked, fmt.Sprintf("%s v%d", n.Name, v.VersionNo))
		return nil
	})
	mtime := time.Date(2023, 5, 1, 10, 0, 0, 0, time.UTC)
	sha, size, err := f.blobs.Put(f.ctx, strings.NewReader("hello world"))
	if err != nil {
		t.Fatal(err)
	}
	head := f.head(t)
	n, v, err := f.svc.PutFile(f.ctx, files.PutFileParams{
		ParentID: f.aliceRoot, Name: "hello", BlobSHA256: sha, Size: size,
		ClientMTime: &mtime, CreatedBy: f.alice.UserID, Device: "Pixel 9",
	})
	if err != nil {
		t.Fatal(err)
	}
	if n.Kind != files.KindFile || *n.CurrentVersionID != v.ID || v.VersionNo != 1 || v.Size != 11 ||
		v.BlobSHA256 != sha || v.MIME != "text/plain; charset=utf-8" || !v.ClientMTime.Equal(mtime) {
		t.Errorf("node = %+v\nversion = %+v", n, v)
	}
	if strings.Join(hooked, ",") != "hello v1" {
		t.Errorf("OnVersionCreated saw %v", hooked)
	}
	if cur, err := f.svc.CurrentVersion(f.ctx, n.ID); err != nil || cur.ID != v.ID {
		t.Errorf("CurrentVersion = %+v, %v", cur, err)
	}
	vs, err := f.svc.Versions(f.ctx, f.alice, n.ID)
	if err != nil || len(vs) != 1 || vs[0].Device != "Pixel 9" || !vs[0].Current || vs[0].CreatedBy != f.alice.UserID {
		t.Errorf("Versions = %+v, %v", vs, err)
	}
	if got := f.opsAfter(t, head); !slices.Equal(got, []string{op(changes.NodeCreated, n.ID)}) {
		t.Errorf("change log = %v", got)
	}
}

func TestPutFileConflictPolicies(t *testing.T) {
	f := newFixture(t)
	orig, _ := f.put(t, f.alice, f.aliceRoot, "Relatório.PDF", "one", "")

	// version (the default): same node, next version, the stored name kept.
	n, v2 := f.put(t, f.alice, f.aliceRoot, decomposedRelatorio, "two", "version")
	if n.ID != orig.ID || v2.VersionNo != 2 || n.Name != "Relatório.PDF" || *n.CurrentVersionID != v2.ID {
		t.Errorf("version: node = %+v, version = %+v", n, v2)
	}
	// rename: a new node next to it, named after the incoming name.
	r, rv := f.put(t, f.alice, f.aliceRoot, decomposedRelatorio, "three", "rename")
	if r.ID == orig.ID || r.Name != "relatório (2).pdf" || rv.VersionNo != 1 {
		t.Errorf("rename: node = %+v, version = %+v", r, rv)
	}
	if r3, _ := f.put(t, f.alice, f.aliceRoot, "RELATÓRIO.pdf", "four", "rename"); r3.Name != "RELATÓRIO (3).pdf" {
		t.Errorf("second rename = %q", r3.Name)
	}
	// fail
	if _, _, err := f.tryPut(f.alice, f.aliceRoot, "relatório.pdf", "five", "fail"); codeOf(err) != "name_conflict" || kindOf(err) != apperr.Conflict {
		t.Errorf("fail: %v", err)
	}
	if _, _, err := f.tryPut(f.alice, f.aliceRoot, "x", "y", "replace"); codeOf(err) != "invalid_on_conflict" {
		t.Errorf("unknown policy: %v", err)
	}
	// A folder never gets versions.
	f.folder(t, f.alice, f.aliceRoot, "Docs")
	if _, _, err := f.tryPut(f.alice, f.aliceRoot, "docs", "z", "version"); codeOf(err) != "name_conflict" {
		t.Errorf("a folder has the name: %v", err)
	}
	if _, _, err := f.tryPut(f.alice, f.aliceRoot, "", "z", ""); codeOf(err) != "invalid_name" {
		t.Errorf("empty name: %v", err)
	}
}

func TestConcurrentPutFileSameName(t *testing.T) {
	f := newFixture(t)
	const n = 8
	run := func(name, policy string) ([]files.Node, []files.Version) {
		nodes, vers, errs := make([]files.Node, n), make([]files.Version, n), make([]error, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				nodes[i], vers[i], errs[i] = f.tryPut(f.alice, f.aliceRoot, name, fmt.Sprint("content ", i), policy)
			}()
		}
		wg.Wait()
		for _, err := range errs {
			if err != nil {
				t.Fatalf("%s: %v", policy, err)
			}
		}
		return nodes, vers
	}

	nodes, vers := run("same.txt", "version")
	numbers := map[int]bool{}
	for i := range n {
		if nodes[i].ID != nodes[0].ID {
			t.Errorf("version: two nodes for one name: %v and %v", nodes[0].ID, nodes[i].ID)
		}
		numbers[vers[i].VersionNo] = true
	}
	if len(numbers) != n {
		t.Errorf("version numbers = %v, want %d distinct", numbers, n)
	}

	nodes, _ = run("copy.txt", "rename")
	names := map[string]bool{}
	for _, nd := range nodes {
		names[nd.Name] = true
	}
	for _, want := range []string{"copy.txt", "copy (2).txt", "copy (8).txt"} {
		if !names[want] {
			t.Errorf("rename: names = %v, missing %q", names, want)
		}
	}
	if len(names) != n {
		t.Errorf("rename: %d distinct names, want %d", len(names), n)
	}
}

func TestPutFileReportsMissingBlob(t *testing.T) {
	f := newFixture(t)
	sha, size, _ := f.blobs.Put(f.ctx, strings.NewReader("gone"))
	if err := f.blobs.Delete(f.ctx, sha); err != nil {
		t.Fatal(err)
	}
	_, _, err := f.svc.PutFile(f.ctx, files.PutFileParams{ParentID: f.aliceRoot, Name: "gone.txt", BlobSHA256: sha, Size: size, CreatedBy: f.alice.UserID})
	if !errors.Is(err, files.ErrBlobMissing) {
		t.Errorf("PutFile with deleted content = %v, want ErrBlobMissing", err)
	}
	// The same check runs under the blob's row lock, which is what a purge holds while it deletes.
	sha, size, _ = f.blobs.Put(f.ctx, strings.NewReader("racing"))
	err = f.st.InTx(f.ctx, func(tx pgx.Tx, _ *db.Queries) error {
		if err := f.svc.ClaimBlob(f.ctx, tx, sha, size); err != nil {
			return err
		}
		return f.blobs.Delete(f.ctx, sha) // a purge that won the race
	})
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = f.svc.PutFile(f.ctx, files.PutFileParams{ParentID: f.aliceRoot, Name: "racing.txt", BlobSHA256: sha, Size: size, CreatedBy: f.alice.UserID})
	if !errors.Is(err, files.ErrBlobMissing) {
		t.Errorf("PutFile over a registered blob whose content is gone = %v, want ErrBlobMissing", err)
	}
	if _, err := f.st.Queries().GetLiveChild(f.ctx, db.GetLiveChildParams{ParentID: &f.aliceRoot, NormalizedName: "racing.txt"}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("no node may be left behind: %v", err)
	}
}

func TestVersionHookErrorRollsBack(t *testing.T) {
	f := newFixture(t)
	f.svc.OnVersionCreated(func(context.Context, pgx.Tx, files.Node, files.Version) error {
		return errors.New("pipeline down")
	})
	if _, _, err := f.tryPut(f.alice, f.aliceRoot, "a.txt", "x", ""); err == nil {
		t.Fatal("a failing hook must fail PutFile")
	}
	if _, err := f.st.Queries().GetLiveChild(f.ctx, db.GetLiveChildParams{ParentID: &f.aliceRoot, NormalizedName: "a.txt"}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("the node must not exist: %v", err)
	}
}

func TestRestoreVersionAddsANewCurrentVersion(t *testing.T) {
	f := newFixture(t)
	n, v1 := f.put(t, f.alice, f.aliceRoot, "a.txt", "one", "")
	f.put(t, f.alice, f.aliceRoot, "a.txt", "two", "")
	hooked := 0
	f.svc.OnVersionCreated(func(context.Context, pgx.Tx, files.Node, files.Version) error {
		hooked++
		return nil
	})
	head := f.head(t)
	v3, err := f.svc.RestoreVersion(f.ctx, f.alice, n.ID, v1.ID)
	if err != nil || v3.VersionNo != 3 || v3.BlobSHA256 != v1.BlobSHA256 || hooked != 1 {
		t.Fatalf("RestoreVersion = %+v, %v (hook ran %d times)", v3, err, hooked)
	}
	if cur, _ := f.svc.CurrentVersion(f.ctx, n.ID); cur.ID != v3.ID {
		t.Errorf("current = %v, want %v", cur.ID, v3.ID)
	}
	if got := f.opsAfter(t, head); !slices.Equal(got, []string{op(changes.NodeUpdated, n.ID)}) {
		t.Errorf("change log = %v", got)
	}
	if _, err := f.svc.RestoreVersion(f.ctx, f.bob, n.ID, v1.ID); kindOf(err) != apperr.NotFound {
		t.Errorf("bob: %v", err)
	}
	_, other := f.put(t, f.alice, f.aliceRoot, "b.txt", "b", "")
	if _, err := f.svc.RestoreVersion(f.ctx, f.alice, n.ID, other.ID); codeOf(err) != "version_not_found" {
		t.Errorf("a version of another file: %v", err)
	}
}

func TestPruneVersionsKeepsTheNewestAndReleasesBlobs(t *testing.T) {
	f := newFixture(t)
	n, v1 := f.put(t, f.alice, f.aliceRoot, "a.txt", "one", "")
	f.put(t, f.alice, f.aliceRoot, "a.txt", "two", "")
	_, v3 := f.put(t, f.alice, f.aliceRoot, "a.txt", "three", "")
	_, shared := f.put(t, f.alice, f.aliceRoot, "b.txt", "two", "")
	head := f.head(t)

	pruned, err := f.svc.PruneVersions(f.ctx, 1, 100)
	if err != nil || pruned != 2 {
		t.Fatalf("PruneVersions = %d, %v; want 2", pruned, err)
	}
	if vs, _ := f.svc.Versions(f.ctx, f.alice, n.ID); len(vs) != 1 || vs[0].ID != v3.ID {
		t.Errorf("versions left = %+v, want only v3", vs)
	}
	if _, found, _ := f.blobs.Stat(f.ctx, v1.BlobSHA256); found {
		t.Error(`the content "one" is no longer used and must be deleted`)
	}
	if _, found, _ := f.blobs.Stat(f.ctx, shared.BlobSHA256); !found {
		t.Error(`the content "two" is still used by b.txt and must stay`)
	}
	if got := f.opsAfter(t, head); !slices.Equal(got, []string{op(changes.NodeUpdated, n.ID)}) {
		t.Errorf("change log = %v", got)
	}
	if again, err := f.svc.PruneVersions(f.ctx, 1, 100); err != nil || again != 0 {
		t.Errorf("second PruneVersions = %d, %v; want 0", again, err)
	}
}

func TestReleaseBlobAsksEveryGate(t *testing.T) {
	f := newFixture(t)
	f.put(t, f.alice, f.aliceRoot, "a.txt", "voice note", "")
	f.put(t, f.alice, f.aliceRoot, "a.txt", "newer", "")
	old := sha256Hex("voice note")

	var asked []string
	inUse := true
	f.svc.BlobInUse(func(_ context.Context, _ pgx.Tx, sha string) (bool, error) {
		asked = append(asked, "first")
		return false, nil
	})
	f.svc.BlobInUse(func(_ context.Context, _ pgx.Tx, sha string) (bool, error) {
		asked = append(asked, "second")
		return inUse && sha == old, nil // a voice note still plays this audio
	})
	if _, err := f.svc.PruneVersions(f.ctx, 1, 100); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := f.blobs.Stat(f.ctx, old); !found {
		t.Error("a gate reported the blob in use: it must stay")
	}
	if strings.Join(asked, ",") != "first,second" {
		t.Errorf("gates asked: %v, want first,second", asked)
	}
	inUse = false
	if deleted, err := f.svc.ReleaseBlob(f.ctx, old); err != nil || !deleted {
		t.Errorf("ReleaseBlob once no gate holds it = %v, %v; want deleted", deleted, err)
	}
	if _, found, _ := f.blobs.Stat(f.ctx, old); found {
		t.Error("the blob must be gone")
	}
	if deleted, err := f.svc.ReleaseBlob(f.ctx, old); err != nil || deleted {
		t.Errorf("ReleaseBlob again = %v, %v; want false, nil", deleted, err)
	}
}

func TestFilesAndFoldersShareTheNamespace(t *testing.T) {
	f := newFixture(t)
	docs := f.folder(t, f.alice, f.aliceRoot, "Documents")
	file, v := f.put(t, f.alice, docs, "contract.pdf", "%PDF-1.7", "")
	if _, err := f.svc.CreateFolder(f.ctx, f.alice, file.ID, "inside"); codeOf(err) != "not_a_folder" {
		t.Errorf("a folder inside a file: %v", err)
	}
	if _, err := f.svc.CreateFolder(f.ctx, f.alice, docs, "CONTRACT.PDF"); codeOf(err) != "name_conflict" {
		t.Errorf("a folder named like a file: %v", err)
	}
	if _, err := f.svc.EnsureFolder(f.ctx, docs, "Contract.pdf", f.alice.UserID); codeOf(err) != "name_conflict" {
		t.Errorf("EnsureFolder over a file: %v", err)
	}
	view, err := f.svc.View(f.ctx, f.alice, file.ID)
	if err != nil || view.Size != 8 || view.MIME != "application/pdf" || *view.CurrentVersionID != v.ID || len(view.Ancestors) != 2 {
		t.Errorf("View = %+v, %v", view, err)
	}
	if path, _, err := f.svc.Location(f.ctx, file.ID); err != nil || path != "/Documents/contract.pdf" {
		t.Errorf("Location = %q, %v", path, err)
	}
}

// "name (n).ext" must still fit in 255 bytes, even when the extension alone nearly fills them.
func TestRenamedNamesFitIn255Bytes(t *testing.T) {
	f := newFixture(t)
	long := "a." + strings.Repeat("x", 253) // 255 bytes, almost all extension
	f.put(t, f.alice, f.aliceRoot, long, "1", "")
	n, _ := f.put(t, f.alice, f.aliceRoot, long, "2", "rename")
	if len(n.Name) > 255 {
		t.Errorf("renamed name has %d bytes", len(n.Name))
	}
	if _, err := files.CleanName(n.Name); err != nil {
		t.Errorf("renamed name is not a valid name: %v", err)
	}
}
