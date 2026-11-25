// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package importer

import (
	"context"
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/syvoray/sfm/server/internal/pipeline"
)

// Summary is what a walk of the source finds before an import copies anything.
type Summary struct {
	Files  int64
	Bytes  int64
	ByKind map[string]int64 // media kind -> files
}

// mediaKinds is the order of pipeline.Probe.MediaKind, in which String lists the kinds.
var mediaKinds = []string{"document", "image", "audio", "video", "archive", "code", "data", "other"}

// Survey walks dir once by the rule Handle walks by (the same function: ignored names and
// directories, links and special files) and opens no file. The media kind of each file is
// pipeline.MediaKind(pipeline.TypeByExtension(ext), ext): the real type needs the content, which
// the probe reads later. A name the SFM refuses is still counted (Handle counts it as failed).
// It fails only when dir is missing or not a directory (apperr.Invalid source_not_found or
// source_not_directory, with Start's details) or when ctx is done.
func Survey(ctx context.Context, dir string) (Summary, error) {
	abs, err := checkSource(dir)
	if err != nil {
		return Summary{}, err
	}
	root, err := filepath.EvalSymlinks(abs) // WalkDir does not enter a root that is a link
	if err != nil {
		return Summary{}, err
	}
	s := Summary{ByKind: map[string]int64{}}
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if p == root {
			return err // nil, or the source itself cannot be read
		}
		if err != nil {
			if d != nil && d.IsDir() {
				return fs.SkipDir // what cannot be read is left out
			}
			return nil
		}
		switch rule(d) {
		case skipTree:
			return fs.SkipDir
		case ignore:
			return nil
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil || !info.Mode().IsRegular() {
			return nil
		}
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(d.Name()), "."))
		s.Files++
		s.Bytes += info.Size()
		s.ByKind[pipeline.MediaKind(pipeline.TypeByExtension(ext), ext)]++
		return nil
	})
	if err != nil {
		return Summary{}, err
	}
	return s, nil
}

// String is the line sfm admin import prints before copying, for example
// "would import 3 files, 1536 bytes (document: 2, image: 1)": the kinds in the order of
// pipeline.Probe.MediaKind (document, image, audio, video, archive, code, data, other), kinds with
// no file left out, and no parentheses when there is no file at all.
func (s Summary) String() string {
	line := fmt.Sprintf("would import %d %s, %d %s", s.Files, plural(s.Files, "file"), s.Bytes, plural(s.Bytes, "byte"))
	var kinds []string
	for _, k := range mediaKinds {
		if n := s.ByKind[k]; n > 0 {
			kinds = append(kinds, fmt.Sprintf("%s: %d", k, n))
		}
	}
	if len(kinds) == 0 {
		return line
	}
	return line + " (" + strings.Join(kinds, ", ") + ")"
}

func plural(n int64, word string) string {
	if n == 1 {
		return word
	}
	return word + "s"
}
