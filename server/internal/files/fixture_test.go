// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package files_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/blob"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/secrets"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

// fixture is a migrated database with two users, alice and bob, each with a personal space.
type fixture struct {
	ctx        context.Context
	st         *store.Store
	accounts   *auth.Service
	signer     *auth.ContentSigner
	blobs      *blob.FS
	svc        *files.Service
	alice, bob auth.Principal
	aliceRoot  uuid.UUID
	bobRoot    uuid.UUID
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)
	if _, err := store.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	kr, err := secrets.New(bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	blobs, err := blob.NewFS(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{ctx: ctx, st: st, blobs: blobs, signer: auth.NewContentSigner(kr, 6*time.Hour)}
	f.svc = files.NewService(st, blobs, f.signer)
	f.accounts = auth.NewService(st, auth.NewTokens(kr, 15*time.Minute), 1440*time.Hour)
	f.accounts.OnUserCreated(f.svc.CreatePersonalSpaceTx)
	f.alice, f.aliceRoot = f.user(t, "alice@example.com", "pt-BR")
	f.bob, f.bobRoot = f.user(t, "bob@example.com", "en")
	return f
}

func (f *fixture) user(t *testing.T, email, locale string) (auth.Principal, uuid.UUID) {
	t.Helper()
	u, err := f.accounts.CreateUser(f.ctx, auth.NewUser{Email: email, Name: email, Password: "12345678", Role: auth.RoleUser, Locale: locale})
	if err != nil {
		t.Fatal(err)
	}
	space, err := f.svc.PersonalSpace(f.ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	root, err := f.svc.SpaceRoot(f.ctx, space)
	if err != nil {
		t.Fatal(err)
	}
	return auth.Principal{UserID: u.ID, Role: auth.RoleUser}, root.ID
}

func (f *fixture) folder(t *testing.T, p auth.Principal, parent uuid.UUID, name string) uuid.UUID {
	t.Helper()
	n, err := f.svc.CreateFolder(f.ctx, p, parent, name)
	if err != nil {
		t.Fatal(err)
	}
	return n.ID
}

func (f *fixture) head(t *testing.T) int64 {
	t.Helper()
	seq, err := changes.Head(f.ctx, f.st.Pool())
	if err != nil {
		t.Fatal(err)
	}
	return seq
}

// opsAfter lists the change log after seq as "<op> <node id>".
func (f *fixture) opsAfter(t *testing.T, seq int64) []string {
	t.Helper()
	entries, err := changes.ReadAfter(f.ctx, f.st.Pool(), seq, 1000)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, e := range entries {
		out = append(out, string(e.Op)+" "+e.NodeID.String())
	}
	return out
}

func op(o changes.Op, id uuid.UUID) string { return string(o) + " " + id.String() }

func codeOf(err error) string {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Code
	}
	return ""
}

func kindOf(err error) apperr.Kind {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Kind
	}
	return ""
}

func sha256Hex(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// put stores content in the blob store and files it as name under parent.
func (f *fixture) put(t *testing.T, p auth.Principal, parent uuid.UUID, name, content, onConflict string) (files.Node, files.Version) {
	t.Helper()
	n, v, err := f.tryPut(p, parent, name, content, onConflict)
	if err != nil {
		t.Fatal(err)
	}
	return n, v
}

func (f *fixture) tryPut(p auth.Principal, parent uuid.UUID, name, content, onConflict string) (files.Node, files.Version, error) {
	sha, size, err := f.blobs.Put(f.ctx, strings.NewReader(content))
	if err != nil {
		return files.Node{}, files.Version{}, err
	}
	return f.svc.PutFile(f.ctx, files.PutFileParams{
		ParentID: parent, Name: name, BlobSHA256: sha, Size: size, CreatedBy: p.UserID, OnConflict: onConflict,
	})
}
