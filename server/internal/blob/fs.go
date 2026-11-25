// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package blob

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

const dirMode = 0o750

// FS stores each blob as <dir>/<sha[0:2]>/<sha[2:4]>/<sha>, written through <dir>/tmp.
// FS implements Store and Adopter. Delete of a missing blob is not an error.
type FS struct {
	dir string
}

var (
	_ Store   = (*FS)(nil)
	_ Adopter = (*FS)(nil)
)

// NewFS creates dir and dir/tmp when missing.
func NewFS(dir string) (*FS, error) {
	if err := os.MkdirAll(filepath.Join(dir, "tmp"), dirMode); err != nil {
		return nil, fmt.Errorf("blob: %w", err)
	}
	return &FS{dir: dir}, nil
}

func (f *FS) path(sha string) string {
	return filepath.Join(f.dir, sha[0:2], sha[2:4], sha)
}

// Put copies r to a temporary file while hashing it, then links the file into place.
func (f *FS) Put(ctx context.Context, r io.Reader) (string, int64, error) {
	tmp, err := os.CreateTemp(filepath.Join(f.dir, "tmp"), "put-*")
	if err != nil {
		return "", 0, fmt.Errorf("blob: %w", err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(tmp, h), ctxReader{ctx: ctx, r: r})
	if err == nil {
		err = tmp.Sync()
	}
	if cerr := tmp.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", 0, fmt.Errorf("blob: write: %w", err)
	}
	sha := hex.EncodeToString(h.Sum(nil))
	if err := f.link(tmp.Name(), sha); err != nil {
		return "", 0, err
	}
	return sha, n, nil
}

// Adopt hashes the file at path and hard-links it into place. When the store already has the
// content, the stored blob stays. When the link is impossible (another volume), it copies.
func (f *FS) Adopt(ctx context.Context, path string) (string, int64, error) {
	sha, size, err := hashFile(ctx, path)
	if err != nil {
		return "", 0, err
	}
	if err := f.AdoptHashed(ctx, path, sha, size); err != nil {
		return "", 0, err
	}
	return sha, size, nil
}

// AdoptHashed hard-links the file at path into place as the blob sha, which the caller computed.
// When the link is impossible (another volume), it copies and checks the hash after all.
func (f *FS) AdoptHashed(ctx context.Context, path, sha string, size int64) error {
	if !validHash(sha) {
		return ErrInvalidHash
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("blob: adopt: %w", err)
	}
	if info.Size() != size {
		return fmt.Errorf("blob: adopt: the file has %d bytes, not %d", info.Size(), size)
	}
	err = f.link(path, sha)
	if err == nil {
		return nil
	}
	if !errors.Is(err, errLink) {
		return err
	}
	src, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("blob: adopt: %w", err)
	}
	defer func() { _ = src.Close() }()
	got, n, err := f.Put(ctx, src)
	if err != nil {
		return err
	}
	if got != sha || n != size {
		return errors.New("blob: adopt: the file does not have the given hash and size")
	}
	return nil
}

// errLink marks a failed os.Link that a copy may work around.
var errLink = errors.New("blob: cannot link")

// link makes src the blob sha. When the store already has the blob, the existing file stays and
// src is left as it is.
func (f *FS) link(src, sha string) error {
	final := f.path(sha)
	if err := os.MkdirAll(filepath.Dir(final), dirMode); err != nil {
		return fmt.Errorf("blob: %w", err)
	}
	if err := os.Link(src, final); err != nil {
		if errors.Is(err, fs.ErrExist) {
			return nil
		}
		return fmt.Errorf("%w: %w", errLink, err)
	}
	// The new name must survive a crash: the database will point at it.
	if err := syncDir(filepath.Dir(final)); err != nil {
		return fmt.Errorf("blob: %w", err)
	}
	return nil
}

// Open opens a blob for reading.
func (f *FS) Open(_ context.Context, sha string) (io.ReadSeekCloser, error) {
	if !validHash(sha) {
		return nil, ErrInvalidHash
	}
	file, err := os.Open(f.path(sha))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("blob: %w", err)
	}
	return file, nil
}

// Stat reports the size of a blob, and whether the store has it.
func (f *FS) Stat(_ context.Context, sha string) (int64, bool, error) {
	if !validHash(sha) {
		return 0, false, ErrInvalidHash
	}
	info, err := os.Stat(f.path(sha))
	if errors.Is(err, fs.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("blob: %w", err)
	}
	return info.Size(), true, nil
}

// LocalPath returns the blob's own path; cleanup does nothing.
func (f *FS) LocalPath(_ context.Context, sha string) (string, func(), error) {
	if !validHash(sha) {
		return "", nil, ErrInvalidHash
	}
	p := f.path(sha)
	if _, err := os.Stat(p); errors.Is(err, fs.ErrNotExist) {
		return "", nil, ErrNotFound
	} else if err != nil {
		return "", nil, fmt.Errorf("blob: %w", err)
	}
	return p, func() {}, nil
}

// Delete removes a blob. Removing a missing blob is not an error.
func (f *FS) Delete(_ context.Context, sha string) error {
	if !validHash(sha) {
		return ErrInvalidHash
	}
	if err := os.Remove(f.path(sha)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("blob: %w", err)
	}
	return nil
}

func hashFile(ctx context.Context, path string) (string, int64, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", 0, fmt.Errorf("blob: adopt: %w", err)
	}
	defer func() { _ = file.Close() }()
	h := sha256.New()
	n, err := io.Copy(h, ctxReader{ctx: ctx, r: file})
	if err != nil {
		return "", 0, fmt.Errorf("blob: adopt: %w", err)
	}
	return hex.EncodeToString(h.Sum(nil)), n, nil
}

func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	err = d.Sync()
	if cerr := d.Close(); err == nil {
		err = cerr
	}
	return err
}

// ctxReader stops a copy once ctx is done: a 50 GiB copy must not outlive its request.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
}
