// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package filestest_test

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/testutil/filestest"
)

func TestWorldHasUsersWithPersonalSpaces(t *testing.T) {
	w := filestest.New(t)
	space, err := w.Files.PersonalSpace(context.Background(), w.UserID)
	if err != nil || space != w.SpaceID {
		t.Fatalf("PersonalSpace = %v, %v; want %v", space, err, w.SpaceID)
	}
	if w.Root.SpaceID != w.SpaceID || w.Root.ParentID != nil || w.Root.Kind != files.KindFolder {
		t.Errorf("root = %+v", w.Root)
	}
	if !strings.HasPrefix(w.Email, "user-") || !strings.HasSuffix(w.Email, "@example.test") {
		t.Errorf("email = %q", w.Email)
	}
	other, email := w.AddUser(t)
	if other == w.UserID || email == w.Email {
		t.Errorf("AddUser returned the first user again: %v %q", other, email)
	}
	if s, err := w.Files.PersonalSpace(context.Background(), other); err != nil || s == w.SpaceID {
		t.Errorf("second user's space = %v, %v", s, err)
	}
}

func TestSecretKeyIs32Bytes(t *testing.T) {
	key, err := base64.StdEncoding.DecodeString(filestest.SecretKeyBase64)
	if err != nil || !bytes.Equal(key, bytes.Repeat([]byte{7}, 32)) {
		t.Errorf("key = %x, %v", key, err)
	}
}

func TestPutFileVersionsTheSameName(t *testing.T) {
	w := filestest.New(t)
	ctx := context.Background()
	n, v1 := w.PutFile(t, ctx, w.Root.ID, "a.txt", []byte("one"))
	n2, v2 := w.PutFile(t, ctx, w.Root.ID, "a.txt", []byte("two"))
	if n2.ID != n.ID || v1.NodeID != n.ID || v2.VersionNo != v1.VersionNo+1 {
		t.Fatalf("v1 = %+v, v2 = %+v", v1, v2)
	}
	cur, err := w.Files.CurrentVersion(ctx, n.ID)
	if err != nil || cur.ID != v2.ID {
		t.Fatalf("current = %+v, %v; want %s", cur, err, v2.ID)
	}
	r, err := w.Blobs.Open(ctx, v2.BlobSHA256)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = r.Close() }()
	if b, _ := io.ReadAll(r); string(b) != "two" {
		t.Errorf("content = %q", b)
	}
}

func TestEnsureFolderIsIdempotent(t *testing.T) {
	w := filestest.New(t)
	ctx := context.Background()
	a, err := w.Files.EnsureFolder(ctx, w.Root.ID, "Photos", w.UserID)
	if err != nil {
		t.Fatal(err)
	}
	b, err := w.Files.EnsureFolder(ctx, w.Root.ID, "Photos", w.UserID)
	if err != nil || b.ID != a.ID || a.Kind != files.KindFolder {
		t.Errorf("a = %+v, b = %+v, err = %v", a, b, err)
	}
}

type ctxKey struct{}

// The pipeline relies on OnVersionCreated running inside PutFile's transaction and receiving
// PutFile's context: job priorities travel in it.
func TestOnVersionCreatedRunsInTheCallersTransactionAndContext(t *testing.T) {
	w := filestest.New(t)
	var seen []string
	w.Files.OnVersionCreated(func(ctx context.Context, tx pgx.Tx, n files.Node, v files.Version) error {
		var visible bool
		err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM file_versions WHERE id = $1)", v.ID).Scan(&visible)
		if err != nil {
			return err
		}
		label, _ := ctx.Value(ctxKey{}).(string)
		seen = append(seen, fmt.Sprintf("%s visible=%v", label, visible))
		return nil
	})
	w.PutFile(t, context.WithValue(context.Background(), ctxKey{}, "caller"), w.Root.ID, "b.txt", []byte("x"))
	if len(seen) != 1 || seen[0] != "caller visible=true" {
		t.Errorf("hook saw %v", seen)
	}
}

func TestFailingHookRollsBackThePut(t *testing.T) {
	w := filestest.New(t)
	ctx := context.Background()
	fail := true
	w.Files.OnVersionCreated(func(context.Context, pgx.Tx, files.Node, files.Version) error {
		if fail {
			return errors.New("hook says no")
		}
		return nil
	})
	sha, size, err := w.Blobs.Put(ctx, strings.NewReader("y"))
	if err != nil {
		t.Fatal(err)
	}
	p := files.PutFileParams{ParentID: w.Root.ID, Name: "c.txt", BlobSHA256: sha, Size: size,
		CreatedBy: w.UserID, OnConflict: "fail"}
	if _, _, err := w.Files.PutFile(ctx, p); err == nil {
		t.Fatal("PutFile succeeded although the hook failed")
	}
	fail = false
	// With OnConflict "fail" this only works if the first attempt left nothing behind.
	if _, _, err := w.Files.PutFile(ctx, p); err != nil {
		t.Fatalf("second PutFile: %v", err)
	}
}
