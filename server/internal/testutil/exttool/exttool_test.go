// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package exttool

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// fakeTB records Skipf and Fatalf instead of stopping the goroutine. The embedded nil TB only
// satisfies the interface; Require must not call anything else.
type fakeTB struct {
	testing.TB
	skipped, failed bool
	msg             string
}

func (f *fakeTB) Helper() {}
func (f *fakeTB) Skipf(format string, args ...any) {
	f.skipped, f.msg = true, fmt.Sprintf(format, args...)
}
func (f *fakeTB) Fatalf(format string, args ...any) {
	f.failed, f.msg = true, fmt.Sprintf(format, args...)
}

// pathWith returns a PATH holding only executables with the given names.
func pathWith(t *testing.T, names ...string) string {
	dir := t.TempDir()
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestRequirePassesWhenEveryProgramExists(t *testing.T) {
	t.Setenv("PATH", pathWith(t, "ffmpeg", "ffprobe"))
	t.Setenv("SFM_TEST_REQUIRE_TOOLS", "")
	f := &fakeTB{}
	Require(f, "ffmpeg", "ffprobe")
	if f.skipped || f.failed {
		t.Errorf("skipped=%v failed=%v msg=%q", f.skipped, f.failed, f.msg)
	}
}

func TestRequireSkipsNamingTheMissingPrograms(t *testing.T) {
	t.Setenv("PATH", pathWith(t, "ffmpeg"))
	t.Setenv("SFM_TEST_REQUIRE_TOOLS", "")
	f := &fakeTB{}
	Require(f, "ffmpeg", "pdfinfo", "pdftoppm")
	if !f.skipped || f.failed {
		t.Fatalf("skipped=%v failed=%v", f.skipped, f.failed)
	}
	want := "missing external programs: pdfinfo, pdftoppm (install them, or set SFM_TEST_REQUIRE_TOOLS=1 to make this a failure)"
	if f.msg != want {
		t.Errorf("msg = %q\nwant  %q", f.msg, want)
	}
}

func TestRequireFailsWhenToolsAreRequired(t *testing.T) {
	t.Setenv("PATH", pathWith(t))
	t.Setenv("SFM_TEST_REQUIRE_TOOLS", "1")
	f := &fakeTB{}
	Require(f, "ffprobe")
	if !f.failed || f.skipped {
		t.Fatalf("skipped=%v failed=%v", f.skipped, f.failed)
	}
	if want := "missing external programs: ffprobe (required because SFM_TEST_REQUIRE_TOOLS=1)"; f.msg != want {
		t.Errorf("msg = %q", f.msg)
	}
}
