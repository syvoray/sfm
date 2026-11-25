// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package thumbs renders and keeps the thumbnails of blobs: two upright JPEGs per blob, 256 and
// 1024 pixels on the longest side and never enlarged, shared by every file with that content.
package thumbs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/syvoray/sfm/server/internal/toolrun"
)

const (
	Small = 256 // longest side, pixels
	Large = 1024
)

// Sizes are the sizes Make renders.
var Sizes = [2]int{Small, Large}

const (
	FromImage = "image" // the same strings as pipeline.Inspection.ThumbSource
	FromVideo = "video"
	FromPDF   = "pdf"
)

// Source describes where the thumbnails of one blob come from.
type Source struct {
	Path        string        // a local copy of the blob
	Kind        string        // FromImage, FromVideo or FromPDF
	Orientation int           // EXIF orientation 1..8 of an image; 0 or 1 is upright
	Rotation    int           // video display rotation, degrees counter-clockwise: 0, 90, 180 or 270
	At          time.Duration // video frame position; when no frame comes out there, the first frame is used
}

// Store keeps the thumbnails under <root>/<sha[0:2]>/<sha>/<size>.jpg.
type Store struct {
	root  string
	tools toolrun.Options
}

// tmpPrefix starts the name of the directory a Make renders in, next to where it publishes.
const tmpPrefix = ".tmp-"

// staleTmp is how old a temporary directory must be before Sweep removes it.
const staleTmp = time.Hour

// NewStore keeps thumbnails under root (the composition root passes <SFM_DATA_DIR>/thumbs).
func NewStore(root string, tools toolrun.Options) *Store {
	return &Store{root: root, tools: tools}
}

// ValidSize reports whether size is one of Sizes.
func ValidSize(size int) bool { return size == Small || size == Large }

// validKey reports whether s is a SHA-256 in 64 lowercase hex digits: the only names that ever
// reach the filesystem.
func validKey(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func (s *Store) dir(sha256 string) string { return filepath.Join(s.root, sha256[:2], sha256) }

// Path is <root>/<sha[0:2]>/<sha>/<size>.jpg, or "" for anything but 64 lowercase hex digits and a valid size.
func (s *Store) Path(sha256 string, size int) string {
	if !validKey(sha256) || !ValidSize(size) {
		return ""
	}
	return filepath.Join(s.dir(sha256), strconv.Itoa(size)+".jpg")
}

// Has reports whether both sizes exist.
func (s *Store) Has(sha256 string) bool {
	for _, size := range Sizes {
		p := s.Path(sha256, size)
		if p == "" {
			return false
		}
		if _, err := os.Stat(p); err != nil {
			return false
		}
	}
	return true
}

// Open opens one thumbnail; errors.Is(err, os.ErrNotExist) when there is none.
func (s *Store) Open(sha256 string, size int) (*os.File, error) {
	p := s.Path(sha256, size)
	if p == "" {
		return nil, fmt.Errorf("thumbs: no thumbnail of size %d for %q: %w", size, sha256, os.ErrNotExist)
	}
	return os.Open(p)
}

// Sweep removes the thumbnails of every blob for which exists is false, and temporary
// directories older than an hour. It returns how many blobs' thumbnails it removed.
func (s *Store) Sweep(ctx context.Context, exists func(ctx context.Context, sha256 string) (bool, error)) (removed int, err error) {
	prefixes, err := os.ReadDir(s.root)
	if errors.Is(err, os.ErrNotExist) {
		return 0, nil // no thumbnail made yet
	}
	if err != nil {
		return 0, fmt.Errorf("thumbs: sweep: %w", err)
	}
	for _, prefix := range prefixes {
		if !prefix.IsDir() {
			continue
		}
		parent := filepath.Join(s.root, prefix.Name())
		entries, err := os.ReadDir(parent)
		if err != nil {
			return removed, fmt.Errorf("thumbs: sweep: %w", err)
		}
		for _, e := range entries {
			if err := ctx.Err(); err != nil {
				return removed, err
			}
			name, full := e.Name(), filepath.Join(parent, e.Name())
			if strings.HasPrefix(name, tmpPrefix) {
				if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > staleTmp {
					_ = os.RemoveAll(full) // a Make that died; a live one is younger than this
				}
				continue
			}
			if !e.IsDir() || !validKey(name) || name[:2] != prefix.Name() {
				continue
			}
			ok, err := exists(ctx, name)
			if err != nil {
				return removed, err
			}
			if ok {
				continue
			}
			if err := os.RemoveAll(full); err != nil {
				return removed, fmt.Errorf("thumbs: sweep: %w", err)
			}
			removed++
		}
	}
	return removed, nil
}
