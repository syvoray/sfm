// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package ingesttest builds, for the ingestion tests, the services of P02 and P04 over a fresh
// database: the only package of P05 that knows their constructors.
package ingesttest

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/blob"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/events"
	"github.com/syvoray/sfm/server/internal/fakeai"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/secrets"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
	"github.com/syvoray/sfm/server/internal/thumbs"
	"github.com/syvoray/sfm/server/internal/toolrun"
)

// Env is a migrated database with the P02 and P04 services, a user who owns a personal space, and
// an ai.Service whose five roles are bound to a fresh fakeai server. The P02 part B probe handler
// is registered on Jobs, which is not running: only Task 16 runs it.
type Env struct {
	Store     *store.Store
	Files     *files.Service
	Blobs     blob.Store
	Jobs      *jobs.Queue
	Runs      *pipeline.Runs
	Artifacts *pipeline.Artifacts
	Hub       *events.Hub
	AI        *ai.Service
	Fake      *fakeai.Server
	UserID    uuid.UUID
	SpaceID   uuid.UUID
	Root      files.Node     // the space root
	Principal auth.Principal // the user, as the API sees him (RoleAdmin)
	Email     string         // owner@example.com
	Auth      *auth.Service
	Signer    *auth.ContentSigner
}

// Password is the password of every user the environment creates.
const Password = "correct horse battery staple"

// device is the device every session of the environment comes from.
var device = auth.Device{Name: "test", Platform: "linux"}

// New builds the environment; every failure ends the test.
func New(t testing.TB) *Env {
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
	log := slog.New(slog.DiscardHandler)
	kr, err := secrets.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	blobs, err := blob.NewFS(filepath.Join(dir, "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	e := &Env{Store: st, Blobs: blobs, Email: "owner@example.com"}
	e.Auth = auth.NewService(st, auth.NewTokens(kr, 15*time.Minute), 1440*time.Hour)
	e.Signer = auth.NewContentSigner(kr, 6*time.Hour)
	e.Files = files.NewService(st, blobs, e.Signer)
	e.Auth.OnUserCreated(e.Files.CreatePersonalSpaceTx)
	e.Hub = events.NewHub(st.Pool(), log)
	issued, err := e.Auth.CreateFirstAdmin(ctx, auth.NewUser{Email: e.Email, Name: "Owner", Password: Password, Locale: "pt-BR"}, device)
	if err != nil {
		t.Fatal(err)
	}
	e.UserID = issued.User.ID
	e.Principal = auth.Principal{UserID: issued.User.ID, SessionID: issued.Session.ID, Role: auth.RoleAdmin}
	if e.SpaceID, err = e.Files.PersonalSpace(ctx, e.UserID); err != nil {
		t.Fatal(err)
	}
	if e.Root, err = e.Files.SpaceRoot(ctx, e.SpaceID); err != nil {
		t.Fatal(err)
	}
	e.Jobs = jobs.New(st, dsn, jobs.Options{Logger: log})
	e.Runs = pipeline.NewRuns(st, e.Files, e.Hub, log)
	e.Artifacts = pipeline.NewArtifacts(st)
	e.AI, e.Fake = fakeai.NewService(t, st)
	// As newBackground does (P02 part B): every new version starts a run and enqueues its probe.
	e.Files.OnVersionCreated(e.Runs.NewVersionHook(e.Jobs))
	e.Files.SetPipelineLookup(e.Runs.Lookup)
	pipeline.NewProber(pipeline.ProberDeps{
		Store: st, Files: e.Files, Blobs: blobs, Runs: e.Runs, Artifacts: e.Artifacts,
		Thumbs: thumbs.NewStore(filepath.Join(dir, "thumbs"), toolrun.Options{}), Tools: toolrun.Options{}, Logger: log,
	}).Register(e.Jobs, 2)
	return e
}

// AddFile stores content in the blob store and puts the file name under the space root
// (OnConflict "version": the same name makes a new version).
func (e *Env) AddFile(t testing.TB, name string, content []byte) (files.Node, files.Version) {
	t.Helper()
	ctx := context.Background()
	sha, size, err := e.Blobs.Put(ctx, bytes.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	n, v, err := e.Files.PutFile(ctx, files.PutFileParams{
		ParentID: e.Root.ID, Name: name, BlobSHA256: sha, Size: size, CreatedBy: e.UserID, OnConflict: "version",
	})
	if err != nil {
		t.Fatal(err)
	}
	return n, v
}

// AddFileFrom is AddFile with the content of a file on disk.
func (e *Env) AddFileFrom(t testing.TB, name, path string) (files.Node, files.Version) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return e.AddFile(t, name, content)
}

// Probed writes p as the version's "probe" artifact and marks the probe stage done, as the P02
// part B probe does, so that a test can call the P05 planner without running the queue.
func (e *Env) Probed(t testing.TB, v files.Version, p pipeline.Probe) {
	t.Helper()
	ctx := context.Background()
	if err := e.Artifacts.Put(ctx, v.ID, "probe", p); err != nil {
		t.Fatal(err)
	}
	if err := e.Runs.SetStage(ctx, v.ID, pipeline.StageProbe, pipeline.Done, ""); err != nil {
		t.Fatal(err)
	}
}

// NewUser creates another user (RoleUser, Password), with a personal space, and returns him as the
// API sees him.
func (e *Env) NewUser(t testing.TB, email string) auth.Principal {
	t.Helper()
	ctx := context.Background()
	u, err := e.Auth.CreateUser(ctx, auth.NewUser{Email: email, Name: email, Password: Password, Role: auth.RoleUser})
	if err != nil {
		t.Fatal(err)
	}
	issued, err := e.Auth.Login(ctx, email, Password, device)
	if err != nil {
		t.Fatal(err)
	}
	return auth.Principal{UserID: u.ID, SessionID: issued.Session.ID, Role: auth.RoleUser}
}

// Token signs the user in with Password and returns an access token, for tests through the HTTP API.
func (e *Env) Token(t testing.TB, email string) string {
	t.Helper()
	issued, err := e.Auth.Login(context.Background(), email, Password, device)
	if err != nil {
		t.Fatal(err)
	}
	return issued.AccessToken
}

// ChangeHead is changes.Head; ChangesSince is changes.ReadAfter(seq, 1000). Both run in a
// transaction of Store, which gives them the db.DBTX they take.
func (e *Env) ChangeHead(t testing.TB) int64 {
	t.Helper()
	var head int64
	if err := e.Store.InTx(context.Background(), func(tx pgx.Tx, _ *db.Queries) error {
		var err error
		head, err = changes.Head(context.Background(), tx)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return head
}

// ChangesSince is changes.ReadAfter(seq, 1000), in a transaction of Store.
func (e *Env) ChangesSince(t testing.TB, seq int64) []changes.Entry {
	t.Helper()
	var out []changes.Entry
	if err := e.Store.InTx(context.Background(), func(tx pgx.Tx, _ *db.Queries) error {
		var err error
		out, err = changes.ReadAfter(context.Background(), tx, seq, 1000)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}
