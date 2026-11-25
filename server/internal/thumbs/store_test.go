// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package thumbs_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/testutil/exttool"
	"github.com/syvoray/sfm/server/internal/testutil/samples"
	"github.com/syvoray/sfm/server/internal/thumbs"
	"github.com/syvoray/sfm/server/internal/toolrun"
)

func TestMakeIsIdempotentAndLeavesNoTemporaryFiles(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	root := t.TempDir()
	s := thumbs.NewStore(root, toolrun.Options{})
	src := thumbs.Source{Path: srcFile(t, "p.png", samples.PNG(64, 64)), Kind: thumbs.FromImage}
	if err := s.Make(context.Background(), key(1), src); err != nil {
		t.Fatal(err)
	}
	first, err := os.Stat(s.Path(key(1), thumbs.Small))
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(root, key(1)[:2], key(1), "256.jpg"); s.Path(key(1), thumbs.Small) != want {
		t.Errorf("path = %s, want %s", s.Path(key(1), thumbs.Small), want)
	}
	if err := s.Make(context.Background(), key(1), src); err != nil {
		t.Fatal(err)
	}
	if again, _ := os.Stat(s.Path(key(1), thumbs.Small)); !again.ModTime().Equal(first.ModTime()) {
		t.Error("the second Make rewrote an existing thumbnail")
	}
	entries, _ := os.ReadDir(filepath.Join(root, key(1)[:2]))
	if len(entries) != 1 || entries[0].Name() != key(1) {
		t.Errorf("left behind: %v", entries)
	}
}

func TestFailedMakeLeavesNothing(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	root := t.TempDir()
	s := thumbs.NewStore(root, toolrun.Options{})
	err := s.Make(context.Background(), key(1), thumbs.Source{Path: srcFile(t, "bad.png", []byte("not an image")), Kind: thumbs.FromImage})
	var ee *toolrun.ExitError
	if !errors.As(err, &ee) {
		t.Fatalf("err = %v, want *toolrun.ExitError", err)
	}
	if s.Has(key(1)) {
		t.Error("Has after a failed Make")
	}
	if entries, _ := os.ReadDir(filepath.Join(root, key(1)[:2])); len(entries) != 0 {
		t.Errorf("left behind: %v", entries)
	}
}

func TestInvalidKeysAndSizesAreRejected(t *testing.T) {
	s := newStore(t)
	for _, bad := range []string{"", "../../etc/passwd", strings.Repeat("g", 64), strings.Repeat("A", 64), key(1)[:63]} {
		if p := s.Path(bad, thumbs.Small); p != "" {
			t.Errorf("Path(%q) = %q", bad, p)
		}
		if err := s.Make(context.Background(), bad, thumbs.Source{Kind: thumbs.FromImage}); err == nil {
			t.Errorf("Make(%q) succeeded", bad)
		}
	}
	if s.Path(key(1), 300) != "" || thumbs.ValidSize(300) || !thumbs.ValidSize(thumbs.Large) {
		t.Error("only 256 and 1024 are valid sizes")
	}
	if _, err := s.Open(key(1), thumbs.Small); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Open of a missing thumbnail = %v", err)
	}
}

func TestSweepRemovesThumbnailsOfDeletedBlobs(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	s := newStore(t)
	for _, k := range []string{key(1), key(2)} {
		if err := s.Make(context.Background(), k, thumbs.Source{Path: srcFile(t, "p.png", samples.PNG(32, 32)), Kind: thumbs.FromImage}); err != nil {
			t.Fatal(err)
		}
	}
	removed, err := s.Sweep(context.Background(), func(_ context.Context, sha string) (bool, error) { return sha == key(1), nil })
	if err != nil || removed != 1 || !s.Has(key(1)) || s.Has(key(2)) {
		t.Errorf("Sweep = %d, %v; has(1)=%v has(2)=%v", removed, err, s.Has(key(1)), s.Has(key(2)))
	}
}

func TestSweepRemovesStaleTemporaryDirectories(t *testing.T) {
	if removed, err := thumbs.NewStore(filepath.Join(t.TempDir(), "none"), toolrun.Options{}).Sweep(context.Background(),
		func(context.Context, string) (bool, error) { return true, nil }); err != nil || removed != 0 {
		t.Errorf("Sweep of a missing root = %d, %v", removed, err)
	}
	root := t.TempDir()
	s := thumbs.NewStore(root, toolrun.Options{})
	stale, fresh := filepath.Join(root, "00", ".tmp-0000000000000001"), filepath.Join(root, "00", ".tmp-0000000000000002")
	for _, d := range []string{stale, fresh} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(stale, old, old); err != nil {
		t.Fatal(err)
	}
	removed, err := s.Sweep(context.Background(), func(context.Context, string) (bool, error) { return true, nil })
	if err != nil || removed != 0 {
		t.Errorf("Sweep = %d, %v", removed, err)
	}
	if _, err := os.Stat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Error("a temporary directory older than an hour survived")
	}
	if _, err := os.Stat(fresh); err != nil {
		t.Error("Sweep removed the directory of a Make that may still run")
	}
}

func TestMakeReplacesAnIncompleteDirectory(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	root := t.TempDir()
	s := thumbs.NewStore(root, toolrun.Options{})
	dir := filepath.Dir(s.Path(key(1), thumbs.Small))
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.Path(key(1), thumbs.Small), []byte("half"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Make(context.Background(), key(1), thumbs.Source{Path: srcFile(t, "p.png", samples.PNG(32, 32)), Kind: thumbs.FromImage}); err != nil {
		t.Fatal(err)
	}
	if !s.Has(key(1)) {
		t.Fatal("no thumbnails after Make")
	}
	if w, _, _ := corners(t, s, key(1), thumbs.Small); w != 32 {
		t.Errorf("small width = %d: the old file was kept", w)
	}
}
