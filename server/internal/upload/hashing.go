// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package upload

import (
	"context"
	"crypto/sha256"
	"encoding"
	"encoding/hex"
	"encoding/json"
	"errors"
	"hash"
	"io"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/tus/tusd/v2/pkg/filestore"
	"github.com/tus/tusd/v2/pkg/handler"
)

// hashStateSuffix names the file, next to an upload's data, that keeps the SHA-256 of the bytes
// written so far. Finishing then only links the data into the blob store: a 50 GiB upload is
// not read a second time, inside a request a proxy may cut.
const hashStateSuffix = ".sha256"

// hashState is the SHA-256 state after the first Offset bytes of an upload.
type hashState struct {
	Offset int64  `json:"offset"`
	State  []byte `json:"state"` // crypto/sha256 MarshalBinary
}

// hashingStore is a tusd filestore whose uploads hash their chunks as they are written.
type hashingStore struct {
	filestore.FileStore
	dir string
}

func newHashingStore(dir string) hashingStore {
	return hashingStore{FileStore: filestore.New(dir), dir: dir}
}

func (h hashingStore) statePath(id string) string { return filepath.Join(h.dir, id+hashStateSuffix) }

func (h hashingStore) NewUpload(ctx context.Context, info handler.FileInfo) (handler.Upload, error) {
	up, err := h.FileStore.NewUpload(ctx, info)
	if err != nil {
		return nil, err
	}
	created, err := up.GetInfo(ctx)
	if err != nil {
		return nil, err
	}
	return &hashingUpload{Upload: up, state: h.statePath(created.ID)}, nil
}

func (h hashingStore) GetUpload(ctx context.Context, id string) (handler.Upload, error) {
	up, err := h.FileStore.GetUpload(ctx, id)
	if err != nil {
		return nil, err
	}
	return &hashingUpload{Upload: up, state: h.statePath(id)}, nil
}

func (h hashingStore) AsTerminatableUpload(up handler.Upload) handler.TerminatableUpload {
	hu := up.(*hashingUpload)
	return terminatable{inner: h.FileStore.AsTerminatableUpload(hu.Upload), state: hu.state}
}

func (h hashingStore) AsLengthDeclarableUpload(up handler.Upload) handler.LengthDeclarableUpload {
	return h.FileStore.AsLengthDeclarableUpload(up.(*hashingUpload).Upload)
}

// completedHash returns the SHA-256 of the upload's first size bytes when the kept state covers
// exactly that many; false means the caller must read the file.
func (h hashingStore) completedHash(id string, size int64) (string, bool) {
	if size == 0 {
		sum := sha256.Sum256(nil)
		return hex.EncodeToString(sum[:]), true
	}
	hasher, ok := loadHashState(h.statePath(id), size)
	if !ok {
		return "", false
	}
	return hex.EncodeToString(hasher.Sum(nil)), true
}

// hashingUpload tees each chunk into the hash kept on disk.
type hashingUpload struct {
	handler.Upload
	state string
}

func (u *hashingUpload) WriteChunk(ctx context.Context, offset int64, src io.Reader) (int64, error) {
	hasher, ok := sha256.New(), true
	if offset > 0 {
		hasher, ok = loadHashState(u.state, offset)
	}
	if !ok {
		// Bytes before this chunk were written without the hash seeing them: from here on the
		// hash is unknown, and Finish reads the file.
		_ = os.Remove(u.state)
		return u.Upload.WriteChunk(ctx, offset, src)
	}
	seen := &countingWriter{w: hasher}
	n, err := u.Upload.WriteChunk(ctx, offset, io.TeeReader(src, seen))
	// The hash may only go on if it saw exactly the bytes that reached the file (a failed write
	// leaves it ahead).
	if seen.n != n || saveHashState(u.state, offset+n, hasher) != nil {
		_ = os.Remove(u.state)
	}
	return n, err
}

// terminatable removes the kept hash along with the upload's data.
type terminatable struct {
	inner handler.TerminatableUpload
	state string
}

func (t terminatable) Terminate(ctx context.Context) error {
	if err := t.inner.Terminate(ctx); err != nil {
		return err
	}
	if err := os.Remove(t.state); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// loadHashState returns the kept hash when it covers exactly offset bytes.
func loadHashState(path string, offset int64) (hash.Hash, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, false
	}
	var st hashState
	if json.Unmarshal(b, &st) != nil || st.Offset != offset {
		return nil, false
	}
	hasher := sha256.New()
	if hasher.(encoding.BinaryUnmarshaler).UnmarshalBinary(st.State) != nil {
		return nil, false
	}
	return hasher, true
}

// saveHashState replaces the kept hash atomically, so a crash leaves the old one or the new one.
func saveHashState(path string, offset int64, hasher hash.Hash) error {
	state, err := hasher.(encoding.BinaryMarshaler).MarshalBinary()
	if err != nil {
		return err
	}
	b, err := json.Marshal(hashState{Offset: offset, State: state})
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

type countingWriter struct {
	w io.Writer
	n int64
}

func (c *countingWriter) Write(p []byte) (int, error) {
	n, err := c.w.Write(p)
	c.n += int64(n)
	return n, err
}

// hashFile reads the whole file: the slow path, when no hash was kept.
func hashFile(ctx context.Context, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	buf := make([]byte, 1<<20)
	for {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		n, err := f.Read(buf)
		h.Write(buf[:n])
		if errors.Is(err, io.EOF) {
			return hex.EncodeToString(h.Sum(nil)), nil
		}
		if err != nil {
			return "", err
		}
	}
}
