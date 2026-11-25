// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package importer_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/importer"
	"github.com/syvoray/sfm/server/internal/jobs"
)

func TestImportRecreatesTheTreeWithNamesAndDates(t *testing.T) {
	e := newEnv(t, true)
	src := tree(t, map[string]string{"a.txt": "alpha", "Photos/2023/pic.png": "png-bytes", "Photos/notes.md": "# n", "empty.txt": ""})
	mtime := time.Date(2020, 1, 2, 3, 4, 5, 123456789, time.UTC)
	if err := os.Chtimes(filepath.Join(src, "a.txt"), mtime, mtime); err != nil {
		t.Fatal(err)
	}
	s := e.run(t, importer.Request{SourceDir: src, UserEmail: e.w.Email, Into: "/Imported"})
	if s.State != "done" || s.Imported != 4 || s.Skipped != 0 || s.Ignored != 0 || s.Failed != 0 || s.Bytes != 17 {
		t.Fatalf("status = %+v", s)
	}
	got, _ := e.paths(t)
	want := map[string]bool{"/Imported/a.txt": true, "/Imported/Photos/2023/pic.png": true, "/Imported/Photos/notes.md": true, "/Imported/empty.txt": true}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("created %v", got)
	}
	for _, c := range e.versions {
		if c.node.Name != "a.txt" {
			continue
		}
		if c.version.ClientMTime == nil || !c.version.ClientMTime.Equal(mtime.Truncate(time.Microsecond)) {
			t.Errorf("a.txt client mtime = %v", c.version.ClientMTime)
		}
		r, err := e.w.Blobs.Open(context.Background(), c.version.BlobSHA256)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(r)
		_ = r.Close()
		if string(b) != "alpha" {
			t.Errorf("a.txt content = %q", b)
		}
	}
}

func TestImportedFilesProbeAtBackfillPriority(t *testing.T) {
	e := newEnv(t, true)
	src := tree(t, map[string]string{"a.txt": "a", "b.txt": "b"})
	e.run(t, importer.Request{SourceDir: src, UserEmail: e.w.Email})
	if len(e.versions) != 2 {
		t.Fatalf("versions = %d", len(e.versions))
	}
	for _, c := range e.versions {
		if c.priority != jobs.PriorityBackfill {
			t.Errorf("%s was created with priority %d in its context, want %d (the probe hook uses it)", c.node.Name, c.priority, jobs.PriorityBackfill)
		}
	}
}

func TestImportRerunSkipsUnchangedFiles(t *testing.T) {
	e := newEnv(t, true)
	src := tree(t, map[string]string{"a.txt": "a", "b/c.txt": "c"})
	req := importer.Request{SourceDir: src, UserEmail: e.w.Email, Into: "/Imported"}
	e.run(t, req)
	again := e.run(t, req)
	if again.State != "done" || again.Imported != 0 || again.Skipped != 2 || len(e.versions) != 2 {
		t.Errorf("second run: %+v, %d versions in total", again, len(e.versions))
	}
}

func TestImportPicksUpChangedAndNewFiles(t *testing.T) {
	e := newEnv(t, true)
	src := tree(t, map[string]string{"a.txt": "one", "keep.txt": "k"})
	req := importer.Request{SourceDir: src, UserEmail: e.w.Email}
	e.run(t, req)
	later := time.Now().Add(time.Hour)
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("two"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(filepath.Join(src, "a.txt"), later, later)
	if err := os.WriteFile(filepath.Join(src, "b.txt"), []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := e.run(t, req)
	if s.Imported != 2 || s.Skipped != 1 {
		t.Errorf("status = %+v", s)
	}
	paths, nodes := e.paths(t)
	if nodes != 3 || !paths["/b.txt"] || renamed(paths) {
		t.Errorf("nodes = %d, paths = %v", nodes, paths)
	}
	var a []created
	for _, c := range e.versions {
		if c.node.Name == "a.txt" {
			a = append(a, c)
		}
	}
	if len(a) != 2 || a[0].node.ID != a[1].node.ID || a[1].version.VersionNo != a[0].version.VersionNo+1 {
		t.Errorf("the changed file must become the next version of the same node: %+v", a)
	}
}

func TestImportResumesAfterInterruption(t *testing.T) {
	e := newEnv(t, false)
	contents := map[string]string{}
	for i := range 30 {
		contents[fmt.Sprintf("f%02d.txt", i)] = fmt.Sprintf("file %d", i)
	}
	src := tree(t, contents)
	id, err := e.im.Start(context.Background(), importer.Request{SourceDir: src, UserEmail: e.w.Email, Into: "/Imported"})
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]uuid.UUID{"import_id": id})
	job := jobs.Job{ID: uuid.Must(uuid.NewV7()), Kind: importer.JobKind, Payload: payload, Attempt: 1}

	ctx, cancel := context.WithCancel(jobs.WithPriority(context.Background(), jobs.PriorityBackfill))
	e.afterVersion = func(n int) {
		if n == 10 {
			cancel() // what a shutdown does in the middle of a PutFile
		}
	}
	if err := e.im.Handle(ctx, job); !errors.Is(err, context.Canceled) {
		t.Fatalf("interrupted Handle = %v, want context.Canceled", err)
	}
	e.afterVersion = nil
	if err := e.im.Handle(jobs.WithPriority(context.Background(), jobs.PriorityBackfill), job); err != nil {
		t.Fatal(err)
	}
	s, _ := e.im.Status(context.Background(), id)
	paths, nodes := e.paths(t)
	if s.State != "done" || s.Imported+s.Skipped != 30 || nodes != 30 {
		t.Errorf("status %+v, %d distinct nodes", s, nodes)
	}
	if renamed(paths) {
		t.Errorf("the resumed import duplicated a file: %v", paths)
	}
}

func TestImportNeverWritesToSource(t *testing.T) {
	e := newEnv(t, true)
	src := tree(t, map[string]string{"a.txt": "a", "d/b.txt": "b"})
	snapshot := func() string {
		var b strings.Builder
		_ = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
			fi, _ := d.Info()
			fmt.Fprintf(&b, "%s %d %v %v\n", p, fi.Size(), fi.ModTime().UnixNano(), fi.Mode())
			return nil
		})
		return b.String()
	}
	for _, p := range []string{filepath.Join(src, "d", "b.txt"), filepath.Join(src, "a.txt")} {
		_ = os.Chmod(p, 0o444)
	}
	_ = os.Chmod(filepath.Join(src, "d"), 0o555)
	_ = os.Chmod(src, 0o555)
	t.Cleanup(func() { _ = os.Chmod(src, 0o755); _ = os.Chmod(filepath.Join(src, "d"), 0o755) })
	before := snapshot()
	if s := e.run(t, importer.Request{SourceDir: src, UserEmail: e.w.Email}); s.State != "done" || s.Imported != 2 {
		t.Fatalf("status = %+v", s)
	}
	if after := snapshot(); after != before {
		t.Errorf("the source changed:\n%s\nbecame\n%s", before, after)
	}
}

func TestImportIgnoresJunkAndSymlinks(t *testing.T) {
	e := newEnv(t, true)
	src := tree(t, map[string]string{"a.txt": "a", ".DS_Store": "x", "._a.txt": "x", "Thumbs.db": "x", "desktop.ini": "x",
		"@eaDir/a.txt/SYNOFILE_THUMB_M.jpg": "x", ".Trashes/old.txt": "x"})
	outside := tree(t, map[string]string{"secret.txt": "outside the source"})
	if err := os.Symlink(filepath.Join(src, "a.txt"), filepath.Join(src, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(src, "linkdir")); err != nil {
		t.Fatal(err)
	}
	s := e.run(t, importer.Request{SourceDir: src, UserEmail: e.w.Email})
	if s.Imported != 1 || s.Ignored != 8 || s.Failed != 0 {
		t.Errorf("status = %+v", s)
	}
	if paths, _ := e.paths(t); !reflect.DeepEqual(paths, map[string]bool{"/a.txt": true}) {
		t.Errorf("created %v", paths)
	}
}

func TestImportCountsUnreadableFilesAsFailed(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can read anything")
	}
	e := newEnv(t, true)
	src := tree(t, map[string]string{"ok.txt": "ok", "secret.txt": "s"})
	secret := filepath.Join(src, "secret.txt")
	if err := os.Chmod(secret, 0o000); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(secret, 0o644) })
	s := e.run(t, importer.Request{SourceDir: src, UserEmail: e.w.Email})
	if s.State != "done" || s.Imported != 1 || s.Failed != 1 || !strings.HasPrefix(s.LastError, "secret.txt: ") {
		t.Errorf("status = %+v", s)
	}
}

func TestImportPutsContentAgainWhenItWasReleased(t *testing.T) {
	e := newEnv(t, false)
	lossy := &losingStore{Store: e.w.Blobs}
	im := importer.New(e.w.Store, e.w.Files, lossy, e.q, slog.New(slog.NewTextHandler(io.Discard, nil)))
	src := tree(t, map[string]string{"a.txt": "alpha"})
	id, err := im.Start(context.Background(), importer.Request{SourceDir: src, UserEmail: e.w.Email})
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]uuid.UUID{"import_id": id})
	job := jobs.Job{ID: uuid.Must(uuid.NewV7()), Kind: importer.JobKind, Payload: payload, Attempt: 1}
	if err := im.Handle(jobs.WithPriority(context.Background(), jobs.PriorityBackfill), job); err != nil {
		t.Fatal(err)
	}
	s, _ := im.Status(context.Background(), id)
	if !lossy.lost.Load() || s.State != "done" || s.Imported != 1 || s.Failed != 0 {
		t.Errorf("lost=%v status=%+v", lossy.lost.Load(), s)
	}
}

func TestImportOfAVanishedSourceFails(t *testing.T) {
	e := newEnv(t, false)
	src := tree(t, map[string]string{"a.txt": "a"})
	id, err := e.im.Start(context.Background(), importer.Request{SourceDir: src, UserEmail: e.w.Email})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(src); err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal(map[string]uuid.UUID{"import_id": id})
	if err := e.im.Handle(context.Background(), jobs.Job{ID: uuid.Must(uuid.NewV7()), Kind: importer.JobKind, Payload: payload, Attempt: 1}); err != nil {
		t.Fatalf("Handle = %v, want nil (retrying cannot help)", err)
	}
	s, _ := e.im.Status(context.Background(), id)
	if s.State != "failed" || s.LastError != "source directory "+src+" is not visible to this worker" {
		t.Errorf("status = %+v", s)
	}
}

func TestImportOfAChangedFileNeverVersionsTheUsersOwnFile(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	own, _ := e.w.PutFile(t, ctx, e.w.Root.ID, "a.txt", []byte("the user's own"))
	src := tree(t, map[string]string{"a.txt": "imported"})
	req := importer.Request{SourceDir: src, UserEmail: e.w.Email}
	e.run(t, req) // becomes "a (2).txt": the user's a.txt is in the way
	later := time.Now().Add(time.Hour)
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("imported, then edited"), 0o644); err != nil {
		t.Fatal(err)
	}
	_ = os.Chtimes(filepath.Join(src, "a.txt"), later, later)
	if s := e.run(t, req); s.State != "done" || s.Imported != 1 {
		t.Fatalf("second run: %+v", s)
	}
	if v, err := e.w.Files.CurrentVersion(ctx, own.ID); err != nil || v.VersionNo != 1 {
		t.Errorf("the user's own a.txt is at version %d (%v): the import must not touch it", v.VersionNo, err)
	}
	var imported []created
	for _, c := range e.versions {
		if c.node.ID != own.ID {
			imported = append(imported, c)
		}
	}
	if len(imported) != 2 || imported[0].node.ID != imported[1].node.ID || imported[1].version.VersionNo != 2 {
		t.Errorf("the edited source file must become version 2 of the file it was imported as: %+v", imported)
	}
}

func TestResumedImportAdoptsTheFileItAlreadyPut(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	src := tree(t, map[string]string{"a.txt": "a"})
	req := importer.Request{SourceDir: src, UserEmail: e.w.Email}
	e.run(t, req)
	// As if the attempt had stopped right after the PutFile's COMMIT, before the entry was done.
	c, err := pgx.Connect(ctx, e.w.DSN)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close(ctx) }()
	if _, err := c.Exec(ctx, "UPDATE import_entries SET state = 'pending', node_id = NULL"); err != nil {
		t.Fatal(err)
	}
	if s := e.run(t, req); s.State != "done" || s.Imported != 0 || s.Skipped != 1 {
		t.Errorf("resumed run: %+v", s)
	}
	if len(e.versions) != 1 {
		t.Errorf("%d versions: the file the earlier attempt put must not get another one", len(e.versions))
	}
}

func TestImportCountsNamesThatAreNotUTF8AsFailed(t *testing.T) {
	e := newEnv(t, true)
	src := tree(t, map[string]string{"ok.txt": "ok"})
	if err := os.WriteFile(filepath.Join(src, "caf\xe9.txt"), []byte("latin-1 name"), 0o644); err != nil {
		t.Skipf("this filesystem refuses names that are not UTF-8: %v", err)
	}
	s := e.run(t, importer.Request{SourceDir: src, UserEmail: e.w.Email})
	if s.State != "done" || s.Imported != 1 || s.Failed != 1 || !utf8.ValidString(s.LastError) {
		t.Errorf("status = %+v", s)
	}
}

func TestImportFollowsASymlinkedSource(t *testing.T) {
	e := newEnv(t, true)
	src := tree(t, map[string]string{"a.txt": "a", "d/b.txt": "b"})
	link := filepath.Join(t.TempDir(), "collection")
	if err := os.Symlink(src, link); err != nil {
		t.Fatal(err)
	}
	if s, err := importer.Survey(context.Background(), link); err != nil || s.Files != 2 {
		t.Errorf("survey of a linked source = %+v, %v", s, err)
	}
	if s := e.run(t, importer.Request{SourceDir: link, UserEmail: e.w.Email}); s.State != "done" || s.Imported != 2 || s.SourceDir != link {
		t.Errorf("status = %+v", s)
	}
}
