// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package upload

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/tus/tusd/v2/pkg/handler"
)

func sumOf(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// The hash of an upload is taken while its chunks arrive, so that finishing a large upload does
// not read it all again. A chunk the hash did not see makes it unknown, never wrong.
func TestHashingStoreKeepsTheHashOfWhatWasWritten(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	hs := newHashingStore(dir)

	up, err := hs.NewUpload(ctx, handler.FileInfo{ID: "whole", Size: 11})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := up.WriteChunk(ctx, 0, strings.NewReader("hello ")); err != nil {
		t.Fatal(err)
	}
	later, err := hs.GetUpload(ctx, "whole") // the next PATCH is another request
	if err != nil {
		t.Fatal(err)
	}
	if _, err := later.WriteChunk(ctx, 6, strings.NewReader("world")); err != nil {
		t.Fatal(err)
	}
	if got, ok := hs.completedHash("whole", 11); !ok || got != sumOf("hello world") {
		t.Errorf("completedHash = %q, %v; want the SHA-256 of hello world", got, ok)
	}
	if _, ok := hs.completedHash("whole", 12); ok {
		t.Error("a hash of fewer bytes than the size must not count")
	}

	gap, err := hs.NewUpload(ctx, handler.FileInfo{ID: "gap", Size: 10})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := gap.WriteChunk(ctx, 0, strings.NewReader("12345")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "gap.sha256")); err != nil { // the kept state went away
		t.Fatal(err)
	}
	if _, err := gap.WriteChunk(ctx, 5, strings.NewReader("67890")); err != nil {
		t.Fatal(err)
	}
	if _, ok := hs.completedHash("gap", 10); ok {
		t.Error("an upload whose first chunk the hash did not see must have no kept hash")
	}

	if err := hs.AsTerminatableUpload(later).Terminate(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "whole.sha256")); !os.IsNotExist(err) {
		t.Errorf("Terminate must remove the kept hash too: %v", err)
	}
}
