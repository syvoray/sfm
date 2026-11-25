// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package blob stores file content by its SHA-256.
package blob

import (
	"context"
	"errors"
	"io"
)

// Store keeps content addressed by its SHA-256 (contract §4.4).
type Store interface {
	// Put stores the content and returns its SHA-256 (lowercase hex). Identical content is stored once.
	Put(ctx context.Context, r io.Reader) (sha256 string, size int64, err error)
	Open(ctx context.Context, sha256 string) (io.ReadSeekCloser, error)
	Stat(ctx context.Context, sha256 string) (size int64, found bool, err error)
	// LocalPath returns a real file path for tools such as ffmpeg and pdftotext. With the
	// filesystem driver it is the blob itself; cleanup is then a no-op. Callers must not write to it.
	LocalPath(ctx context.Context, sha256 string) (path string, cleanup func(), err error)
	Delete(ctx context.Context, sha256 string) error
}

// Adopter is implemented by stores that can take over a local file without copying its bytes.
type Adopter interface {
	// Adopt hashes the file at path and makes it the blob with that hash. Nobody may write to the
	// file afterwards; the caller may remove its own name for it.
	Adopt(ctx context.Context, path string) (sha256 string, size int64, err error)
	// AdoptHashed is Adopt for a file whose SHA-256 the caller already knows (an upload hashed
	// while it arrived): the file is taken over without being read, once its size checks out.
	AdoptHashed(ctx context.Context, path, sha256 string, size int64) error
}

var (
	// ErrNotFound is returned by Open and LocalPath when the store has no such blob.
	ErrNotFound = errors.New("blob: not found")
	// ErrInvalidHash is returned for anything that is not 64 lowercase hexadecimal digits.
	ErrInvalidHash = errors.New("blob: invalid hash")
)

// validHash reports whether s is 64 lowercase hexadecimal digits. Every method checks it before
// building a path, so a hash can never name a file outside the store.
func validHash(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}
