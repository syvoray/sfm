// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/blob"
	"github.com/syvoray/sfm/server/internal/events"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/httpapi"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
	"github.com/syvoray/sfm/server/internal/secrets"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
	"github.com/syvoray/sfm/server/internal/upload"
)

// testEnv is the whole API over a fresh database, wired the way serve wires it.
type testEnv struct {
	t       *testing.T
	h       http.Handler
	st      *store.Store
	auth    *auth.Service
	blobs   *blob.FS
	files   *files.Service
	signer  *auth.ContentSigner // the one Deps.Content gets (Task 14 signs tokens with it)
	uploads *upload.Service
	hub     *events.Hub
}

// newTestEnv builds the environment; opts may adjust the dependencies before the handler is built.
func newTestEnv(t *testing.T, opts ...func(*httpapi.Deps)) *testEnv {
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
	kr, err := secrets.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	e := &testEnv{t: t, st: st}
	e.auth = auth.NewService(st, auth.NewTokens(kr, 15*time.Minute), 1440*time.Hour)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	d := httpapi.Deps{
		Logger:     log,
		Ready:      st,
		InstanceID: uuid.MustParse("018f3b5e-7c1a-7000-8000-000000000001"),
		Auth:       e.auth,
		// A still clock for the rate limiter: attempts made in a row count as made at once, however
		// long their password checks take on a loaded machine.
		Clock: func() time.Time { return limiterTime },
	}
	dataDir := t.TempDir()
	if e.blobs, err = blob.NewFS(filepath.Join(dataDir, "blobs")); err != nil {
		t.Fatal(err)
	}
	signer := auth.NewContentSigner(kr, 6*time.Hour)
	e.signer = signer
	e.files = files.NewService(st, e.blobs, signer)
	e.auth.OnUserCreated(e.files.CreatePersonalSpaceTx)
	d.Files, d.Content, d.Blobs = e.files, signer, e.blobs
	d.Features = []string{"files"}
	d.Limits = map[string]int64{"max_upload_bytes": 1 << 20}
	e.uploads, err = upload.New(upload.Config{Dir: filepath.Join(dataDir, "uploads"), MaxSize: 1 << 20, TTL: 168 * time.Hour},
		st, e.files, e.blobs, e.auth, log)
	if err != nil {
		t.Fatal(err)
	}
	d.Uploads = e.uploads
	e.hub = events.NewHub(st.Pool(), log)
	hubCtx, stopHub := context.WithCancel(ctx)
	hubDone := make(chan struct{})
	go func() {
		_ = e.hub.Run(hubCtx)
		close(hubDone)
	}()
	t.Cleanup(func() { stopHub(); <-hubDone })
	waitCtx, cancelWait := context.WithTimeout(ctx, 10*time.Second)
	defer cancelWait()
	if err := e.hub.WaitListening(waitCtx); err != nil {
		t.Fatal(err)
	}
	d.Events = e.hub
	for _, o := range opts {
		o(&d)
	}
	e.h = httpapi.NewHandler(d)
	return e
}

// request builds a request with an optional bearer token and an optional JSON body.
func request(method, target, token string, body any) *http.Request {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			panic(err)
		}
		rd = bytes.NewReader(b)
	}
	req := httptest.NewRequest(method, target, rd)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return req
}

func (e *testEnv) call(method, target, token string, body any) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, request(method, target, token, body))
	return rec
}

// checked serves the request and validates the response against the contract.
func (e *testEnv) checked(method, target, token string, body any) *httptest.ResponseRecorder {
	e.t.Helper()
	req := request(method, target, token, body)
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	assertMatchesContract(e.t, req, rec)
	return rec
}

// decode fails the test unless the status is want, and decodes the JSON body.
func decode[T any](t *testing.T, rec *httptest.ResponseRecorder, want int) T {
	t.Helper()
	var v T
	if rec.Code != want {
		t.Fatalf("status = %d, want %d: %s", rec.Code, want, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode: %v: %s", err, rec.Body.String())
	}
	return v
}

// problemCode fails the test unless rec is a problem with the given status, and returns its code.
func problemCode(t *testing.T, rec *httptest.ResponseRecorder, status int) string {
	t.Helper()
	if rec.Code != status {
		t.Errorf("status = %d, want %d: %s", rec.Code, status, rec.Body.String())
	}
	code, _ := decodeProblem(t, rec)["code"].(string)
	return code
}

const adminPassword = "correct horse battery staple"

// limiterTime is the instant the test environment's rate limiter always sees.
var limiterTime = time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)

// setup creates the first admin through POST /v1/setup.
func (e *testEnv) setup() gen.AuthSession {
	e.t.Helper()
	return decode[gen.AuthSession](e.t, e.call("POST", "/v1/setup", "", map[string]any{
		"email": "admin@example.com", "name": "Admin", "password": adminPassword,
		"locale": "pt-BR", "device_name": "test", "platform": "linux",
	}), http.StatusCreated)
}

func (e *testEnv) login(email, password string) gen.AuthSession {
	e.t.Helper()
	return decode[gen.AuthSession](e.t, e.call("POST", "/v1/auth/login", "", map[string]any{
		"email": email, "password": password, "device_name": "test", "platform": "linux",
	}), http.StatusOK)
}

// addUser has the admin create a plain user, and signs that user in.
func (e *testEnv) addUser(adminToken, email string) gen.AuthSession {
	e.t.Helper()
	decode[gen.User](e.t, e.call("POST", "/v1/admin/users", adminToken, map[string]any{
		"email": email, "name": email, "password": "12345678", "role": "user",
	}), http.StatusCreated)
	return e.login(email, "12345678")
}

// root returns the root folder of the user's personal space.
func (e *testEnv) root(token string) uuid.UUID {
	e.t.Helper()
	page := decode[gen.SpacePage](e.t, e.call("GET", "/v1/spaces", token, nil), http.StatusOK)
	return page.Items[0].RootId
}

// mkdir creates a folder through the API and returns its id.
func (e *testEnv) mkdir(token string, parent uuid.UUID, name string) uuid.UUID {
	e.t.Helper()
	n := decode[gen.Node](e.t, e.call("POST", "/v1/folders", token, map[string]any{"parent_id": parent, "name": name}), http.StatusCreated)
	return n.Id
}

// putFile stores content and files it under parent for owner, as an upload would.
func (e *testEnv) putFile(owner, parent uuid.UUID, name, content string) uuid.UUID {
	e.t.Helper()
	sha, size, err := e.blobs.Put(context.Background(), bytes.NewReader([]byte(content)))
	if err != nil {
		e.t.Fatal(err)
	}
	n, _, err := e.files.PutFile(context.Background(), files.PutFileParams{
		ParentID: parent, Name: name, BlobSHA256: sha, Size: size, CreatedBy: owner,
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return n.ID
}

// server serves the handler on a real listener, for clients that stream (tus, SSE).
func (e *testEnv) server() *httptest.Server {
	srv := httptest.NewServer(e.h)
	e.t.Cleanup(srv.Close)
	return srv
}
