// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package blob_test

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/syvoray/sfm/server/internal/blob"
)

const helloSHA = "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9" // "hello world"

func newFS(t *testing.T) (*blob.FS, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "blobs")
	f, err := blob.NewFS(dir)
	if err != nil {
		t.Fatal(err)
	}
	return f, dir
}

// stored lists the regular files under dir, tmp excluded.
func stored(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && d.Name() == "tmp" {
			return filepath.SkipDir
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func tmpEntries(t *testing.T, dir string) int {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(dir, "tmp"))
	if err != nil {
		t.Fatal(err)
	}
	return len(entries)
}

func TestPutStoresByHashOnce(t *testing.T) {
	ctx := context.Background()
	f, dir := newFS(t)
	for range 2 {
		sha, size, err := f.Put(ctx, strings.NewReader("hello world"))
		if err != nil || sha != helloSHA || size != 11 {
			t.Fatalf("Put = %s, %d, %v", sha, size, err)
		}
	}
	want := filepath.Join("b9", "4d", helloSHA)
	if got := stored(t, dir); len(got) != 1 || got[0] != want {
		t.Errorf("stored files = %v, want [%s]", got, want)
	}
	if n := tmpEntries(t, dir); n != 0 {
		t.Errorf("%d files left in tmp", n)
	}
}

func TestOpenStatLocalPathDelete(t *testing.T) {
	ctx := context.Background()
	f, _ := newFS(t)
	sha, _, _ := f.Put(ctx, strings.NewReader("hello world"))

	rc, err := f.Open(ctx, sha)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rc.Seek(6, io.SeekStart); err != nil {
		t.Fatal(err)
	}
	rest, _ := io.ReadAll(rc)
	_ = rc.Close()
	if string(rest) != "world" {
		t.Errorf("read after Seek = %q", rest)
	}
	if size, found, err := f.Stat(ctx, sha); err != nil || !found || size != 11 {
		t.Errorf("Stat = %d, %v, %v", size, found, err)
	}
	path, cleanup, err := f.LocalPath(ctx, sha)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "hello world" {
		t.Errorf("LocalPath content = %q", b)
	}
	cleanup()
	if _, err := os.Stat(path); err != nil {
		t.Errorf("cleanup must not remove the blob: %v", err)
	}

	if err := f.Delete(ctx, sha); err != nil {
		t.Fatal(err)
	}
	if _, found, err := f.Stat(ctx, sha); err != nil || found {
		t.Errorf("Stat after Delete = %v, %v", found, err)
	}
	if _, err := f.Open(ctx, sha); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("Open after Delete = %v, want ErrNotFound", err)
	}
	if _, _, err := f.LocalPath(ctx, sha); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("LocalPath after Delete = %v, want ErrNotFound", err)
	}
	if err := f.Delete(ctx, sha); err != nil {
		t.Errorf("deleting a missing blob = %v, want nil", err)
	}
}

func TestMalformedHashesAreRefused(t *testing.T) {
	ctx := context.Background()
	f, _ := newFS(t)
	for _, bad := range []string{"", "../../etc/passwd", strings.ToUpper(helloSHA), helloSHA[:63], helloSHA + "0", "zz" + helloSHA[2:]} {
		if _, err := f.Open(ctx, bad); !errors.Is(err, blob.ErrInvalidHash) {
			t.Errorf("Open(%q) = %v", bad, err)
		}
		if _, _, err := f.Stat(ctx, bad); !errors.Is(err, blob.ErrInvalidHash) {
			t.Errorf("Stat(%q) = %v", bad, err)
		}
		if _, _, err := f.LocalPath(ctx, bad); !errors.Is(err, blob.ErrInvalidHash) {
			t.Errorf("LocalPath(%q) = %v", bad, err)
		}
		if err := f.Delete(ctx, bad); !errors.Is(err, blob.ErrInvalidHash) {
			t.Errorf("Delete(%q) = %v", bad, err)
		}
	}
}

func TestAdoptLinksTheFileWithoutCopying(t *testing.T) {
	ctx := context.Background()
	f, dir := newFS(t)
	src := filepath.Join(filepath.Dir(dir), "upload.bin")
	if err := os.WriteFile(src, []byte("hello world"), 0o640); err != nil {
		t.Fatal(err)
	}
	sha, size, err := f.Adopt(ctx, src)
	if err != nil || sha != helloSHA || size != 11 {
		t.Fatalf("Adopt = %s, %d, %v", sha, size, err)
	}
	path, _, _ := f.LocalPath(ctx, sha)
	a, _ := os.Stat(src)
	b, _ := os.Stat(path)
	if !os.SameFile(a, b) {
		t.Error("the blob must be a hard link to the adopted file")
	}
	if err := os.Remove(src); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(path); string(got) != "hello world" {
		t.Errorf("blob after removing the source = %q", got)
	}
}

func TestAdoptOfStoredContentKeepsTheStoredBlob(t *testing.T) {
	ctx := context.Background()
	f, dir := newFS(t)
	if _, _, err := f.Put(ctx, strings.NewReader("hello world")); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(filepath.Dir(dir), "again.bin")
	if err := os.WriteFile(src, []byte("hello world"), 0o640); err != nil {
		t.Fatal(err)
	}
	if sha, _, err := f.Adopt(ctx, src); err != nil || sha != helloSHA {
		t.Fatalf("Adopt = %s, %v", sha, err)
	}
	path, _, _ := f.LocalPath(ctx, helloSHA)
	a, _ := os.Stat(src)
	b, _ := os.Stat(path)
	if os.SameFile(a, b) {
		t.Error("content already stored: the existing blob stays, the source is not linked over it")
	}
	if got := stored(t, dir); len(got) != 1 {
		t.Errorf("stored = %v", got)
	}
}

func TestConcurrentPutsOfTheSameContent(t *testing.T) {
	ctx := context.Background()
	f, dir := newFS(t)
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, errs[i] = f.Put(ctx, strings.NewReader(strings.Repeat("x", 1<<20)))
		}()
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if got := stored(t, dir); len(got) != 1 {
		t.Errorf("stored = %v, want one blob", got)
	}
	if n := tmpEntries(t, dir); n != 0 {
		t.Errorf("%d files left in tmp", n)
	}
}

type failingReader struct{ n int }

func (r *failingReader) Read(p []byte) (int, error) {
	if r.n > 0 {
		r.n--
		return copy(p, "data"), nil
	}
	return 0, errors.New("connection reset")
}

func TestFailedPutLeavesNothing(t *testing.T) {
	f, dir := newFS(t)
	if _, _, err := f.Put(context.Background(), &failingReader{n: 3}); err == nil {
		t.Fatal("Put must fail when the reader fails")
	}
	if got := stored(t, dir); len(got) != 0 {
		t.Errorf("stored = %v", got)
	}
	if n := tmpEntries(t, dir); n != 0 {
		t.Errorf("%d files left in tmp", n)
	}
}

// An upload is hashed while it arrives: AdoptHashed links the file under the known hash without
// reading it, after checking the size.
func TestAdoptHashedLinksWithoutReading(t *testing.T) {
	ctx := context.Background()
	f, dir := newFS(t)
	src := filepath.Join(filepath.Dir(dir), "hashed.bin")
	if err := os.WriteFile(src, []byte("hello world"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := f.AdoptHashed(ctx, src, helloSHA, 12); err == nil {
		t.Error("a size that does not match the file must be refused")
	}
	if err := f.AdoptHashed(ctx, src, "../../etc/passwd", 11); !errors.Is(err, blob.ErrInvalidHash) {
		t.Errorf("malformed hash = %v, want ErrInvalidHash", err)
	}
	if err := f.AdoptHashed(ctx, src, helloSHA, 11); err != nil {
		t.Fatal(err)
	}
	path, _, _ := f.LocalPath(ctx, helloSHA)
	a, _ := os.Stat(src)
	b, _ := os.Stat(path)
	if !os.SameFile(a, b) {
		t.Error("the blob must be a hard link to the file")
	}
}
