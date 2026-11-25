// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package filestest is the world the worker tests run in: a migrated database with the P02 part
// A services over it, wired the way cli.newApp wires them, and a user with a personal space.
package filestest

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/blob"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/secrets"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

// SecretKeyBase64 is the SFM_SECRET_KEY of every World: 32 bytes of 0x07.
const SecretKeyBase64 = "BwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwc="

// World is a migrated database with the P02 part A services over it, a temporary data directory
// laid out the way `sfm serve` lays out SFM_DATA_DIR, and one user who owns a personal space.
type World struct {
	DSN     string
	DataDir string
	Store   *store.Store
	Files   *files.Service
	Blobs   blob.Store // a *blob.FS at <DataDir>/blobs, where sfm serve keeps them
	Signer  *auth.ContentSigner
	UserID  uuid.UUID
	Email   string // "user-<n>@example.test"
	SpaceID uuid.UUID
	Root    files.Node

	accounts *auth.Service
}

var users atomic.Int64

// New builds a World; everything it opens closes when the test ends.
func New(t testing.TB) *World {
	t.Helper()
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)
	if _, err := store.Migrate(ctx, dsn); err != nil {
		t.Fatalf("filestest: migrate: %v", err)
	}
	st, err := store.Open(ctx, dsn, 10*time.Second)
	if err != nil {
		t.Fatalf("filestest: open store: %v", err)
	}
	t.Cleanup(st.Close)
	key, err := base64.StdEncoding.DecodeString(SecretKeyBase64)
	if err != nil {
		t.Fatalf("filestest: secret key: %v", err)
	}
	keyring, err := secrets.New(key)
	if err != nil {
		t.Fatalf("filestest: keyring: %v", err)
	}
	dataDir := t.TempDir()
	blobs, err := blob.NewFS(filepath.Join(dataDir, "blobs"))
	if err != nil {
		t.Fatalf("filestest: blobs: %v", err)
	}
	signer := auth.NewContentSigner(keyring, 6*time.Hour)
	fs := files.NewService(st, blobs, signer)
	accounts := auth.NewService(st, auth.NewTokens(keyring, 15*time.Minute), 24*time.Hour)
	accounts.OnUserCreated(fs.CreatePersonalSpaceTx)
	w := &World{DSN: dsn, DataDir: dataDir, Store: st, Files: fs, Blobs: blobs, Signer: signer, accounts: accounts}
	w.UserID, w.Email = w.AddUser(t)
	if w.SpaceID, err = fs.PersonalSpace(ctx, w.UserID); err != nil {
		t.Fatalf("filestest: personal space: %v", err)
	}
	if w.Root, err = fs.SpaceRoot(ctx, w.SpaceID); err != nil {
		t.Fatalf("filestest: space root: %v", err)
	}
	return w
}

// AddUser creates another user with a personal space.
func (w *World) AddUser(t testing.TB) (userID uuid.UUID, email string) {
	t.Helper()
	n := users.Add(1)
	email = fmt.Sprintf("user-%d@example.test", n)
	u, err := w.accounts.CreateUser(context.Background(), auth.NewUser{
		Email: email, Name: fmt.Sprintf("User %d", n), Password: "filestest-password", Role: auth.RoleUser,
	})
	if err != nil {
		t.Fatalf("filestest: create user: %v", err)
	}
	return u.ID, u.Email
}

// PutFile stores content in the blob store and puts it under parentID as w.UserID with
// OnConflict "version". ctx is the one the OnVersionCreated hooks receive.
func (w *World) PutFile(t testing.TB, ctx context.Context, parentID uuid.UUID, name string, content []byte) (files.Node, files.Version) {
	t.Helper()
	sha, size, err := w.Blobs.Put(ctx, bytes.NewReader(content))
	if err != nil {
		t.Fatalf("filestest: put blob: %v", err)
	}
	n, v, err := w.Files.PutFile(ctx, files.PutFileParams{
		ParentID: parentID, Name: name, BlobSHA256: sha, Size: size, CreatedBy: w.UserID, OnConflict: "version",
	})
	if err != nil {
		t.Fatalf("filestest: put file: %v", err)
	}
	return n, v
}
