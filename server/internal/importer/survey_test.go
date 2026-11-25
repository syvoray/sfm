// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package importer_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/importer"
)

func TestSurveyCountsWhatAnImportWouldBringIn(t *testing.T) {
	src := tree(t, map[string]string{
		"a.txt":              "hello",          // document
		"docs/report.pdf":    "%PDF-1.4 fake",  // document, by its extension: the survey reads no content
		"photos/IMG_1.JPG":   "jpeg",           // image
		"music/song.mp3":     "mp3",            // audio
		"code/main.go":       "package main\n", // code
		"notes":              "x",              // other: no extension
		".DS_Store":          "ds",             // ignored
		"photos/._IMG_1.JPG": "appledouble",    // ignored
		"@eaDir/thumb.jpg":   "t",              // inside a skipped directory
	})
	if err := os.Symlink(filepath.Join(src, "a.txt"), filepath.Join(src, "link.txt")); err != nil {
		t.Fatal(err)
	}
	s, err := importer.Survey(context.Background(), src)
	if err != nil {
		t.Fatal(err)
	}
	want := importer.Summary{Files: 6, Bytes: 39, ByKind: map[string]int64{"document": 2, "image": 1, "audio": 1, "code": 1, "other": 1}}
	if !reflect.DeepEqual(s, want) {
		t.Errorf("survey = %+v, want %+v", s, want)
	}
	if got := s.String(); got != "would import 6 files, 39 bytes (document: 2, image: 1, audio: 1, code: 1, other: 1)" {
		t.Errorf("line = %q", got)
	}
}

func TestSurveyChecksTheSourceLikeStart(t *testing.T) {
	src := tree(t, map[string]string{"a.txt": "a"})
	missing, file := filepath.Join(src, "missing"), filepath.Join(src, "a.txt")
	for _, c := range []struct{ dir, code, detail string }{
		{missing, "source_not_found", "source directory " + missing + " does not exist"},
		{file, "source_not_directory", file + " is not a directory"},
	} {
		_, err := importer.Survey(context.Background(), c.dir)
		var ae *apperr.Error
		if kind, code := codeOf(err); kind != apperr.Invalid || code != c.code || !errors.As(err, &ae) || ae.Detail != c.detail {
			t.Errorf("%s: %v", c.dir, err)
		}
	}
	if s, err := importer.Survey(context.Background(), t.TempDir()); err != nil || s.String() != "would import 0 files, 0 bytes" {
		t.Errorf("empty source: %q, %v", s.String(), err)
	}
}
