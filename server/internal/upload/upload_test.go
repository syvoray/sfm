// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package upload_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/blob"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/secrets"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
	"github.com/syvoray/sfm/server/internal/upload"
)

type env struct {
	ctx   context.Context
	files *files.Service
	blobs *blob.FS
	svc   *upload.Service
	srv   *httptest.Server
	dir   string
	logs  *bytes.Buffer
	user  auth.Principal
}

// problem is a minimal upload.Problem: the status of the error kind and its code as the body.
func problem(_ context.Context, err error) (int, http.Header, []byte) {
	status := http.StatusInternalServerError
	var ae *apperr.Error
	if errors.As(err, &ae) {
		status = map[apperr.Kind]int{apperr.Unauthenticated: 401, apperr.NotFound: 404, apperr.Conflict: 409, apperr.Invalid: 422}[ae.Kind]
		return status, http.Header{"Content-Type": {"application/problem+json"}}, []byte(`{"code":"` + ae.Code + `"}`)
	}
	return status, http.Header{"Content-Type": {"application/problem+json"}}, []byte(`{"code":"internal"}`)
}

func newEnv(t *testing.T) *env { return newEnvDSN(t, "") }

// newEnvDSN is newEnv with extra parameters appended to the database URL (pool settings).
func newEnvDSN(t *testing.T, dsnSuffix string) *env {
	t.Helper()
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)
	if _, err := store.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, dsn+dsnSuffix, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	kr, _ := secrets.New(bytes.Repeat([]byte{3}, 32))
	dir := t.TempDir()
	blobs, err := blob.NewFS(filepath.Join(dir, "blobs"))
	if err != nil {
		t.Fatal(err)
	}
	fs := files.NewService(st, blobs, auth.NewContentSigner(kr, time.Hour))
	accounts := auth.NewService(st, auth.NewTokens(kr, 15*time.Minute), time.Hour)
	accounts.OnUserCreated(fs.CreatePersonalSpaceTx)
	is, err := accounts.CreateFirstAdmin(ctx, auth.NewUser{Email: "a@example.com", Name: "A", Password: "12345678"},
		auth.Device{Name: "Pixel 9", Platform: "android"})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{ctx: ctx, files: fs, blobs: blobs, dir: filepath.Join(dir, "uploads"), logs: &bytes.Buffer{},
		user: auth.Principal{UserID: is.User.ID, SessionID: is.Session.ID, Role: auth.RoleAdmin}}
	log := slog.New(slog.NewJSONHandler(e.logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	e.svc, err = upload.New(upload.Config{Dir: e.dir, MaxSize: 1 << 20, TTL: 168 * time.Hour}, st, fs, blobs, accounts, log)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	e.svc.Register(mux, problem)
	e.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" { // what the authentication middleware does
			r = r.WithContext(auth.WithPrincipal(r.Context(), e.user))
		}
		mux.ServeHTTP(w, r)
	}))
	t.Cleanup(e.srv.Close)
	return e
}

func (e *env) do(t *testing.T, method, url string, header map[string]string, body string) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(method, e.srv.URL+url, strings.NewReader(body))
	req.Header.Set("Tus-Resumable", "1.0.0")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := e.srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, resp.Body)
	_ = resp.Body.Close()
	return resp
}

// start creates an upload of size bytes called name and returns its secret.
func (e *env) start(t *testing.T, name string, size int) string {
	t.Helper()
	return e.startWith(t, size, "name "+base64.StdEncoding.EncodeToString([]byte(name)))
}

// startWith creates an upload of size bytes with the given Upload-Metadata.
func (e *env) startWith(t *testing.T, size int, metadata string) string {
	t.Helper()
	res := e.do(t, "POST", "/v1/uploads", map[string]string{
		"Authorization": "Bearer x", "Upload-Length": strconv.Itoa(size), "Upload-Metadata": metadata,
	}, "")
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create = %d", res.StatusCode)
	}
	return path.Base(res.Header.Get("Location"))
}

func (e *env) send(t *testing.T, secret string, offset int, chunk string) *http.Response {
	t.Helper()
	return e.do(t, "PATCH", "/v1/uploads/"+secret, map[string]string{
		"Upload-Offset": strconv.Itoa(offset), "Content-Type": "application/offset+octet-stream",
	}, chunk)
}

func TestFinalizeIsIdempotent(t *testing.T) {
	e := newEnv(t)
	var failing atomic.Bool
	failing.Store(true)
	e.files.OnVersionCreated(func(context.Context, pgx.Tx, files.Node, files.Version) error {
		if failing.Load() {
			return errors.New("pipeline unavailable")
		}
		return nil
	})
	secret := e.start(t, "a.txt", 5)
	if res := e.send(t, secret, 0, "hello"); res.StatusCode != http.StatusInternalServerError {
		t.Fatalf("finishing with a failing hook = %d, want 500", res.StatusCode)
	}
	failing.Store(false)

	results := make([]upload.Result, 4)
	errs := make([]error, 4)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = e.svc.Finish(e.ctx, secret)
		}()
	}
	wg.Wait()
	for i := range results {
		if errs[i] != nil || results[i] != results[0] {
			t.Fatalf("Finish #%d = %+v, %v; want %+v for every call", i, results[i], errs[i], results[0])
		}
	}
	if results[0].Size != 5 {
		t.Errorf("size = %d", results[0].Size)
	}
	vs, err := e.files.Versions(e.ctx, e.user, results[0].NodeID)
	if err != nil || len(vs) != 1 {
		t.Errorf("versions = %d, %v; want exactly one", len(vs), err)
	}
	if h := e.do(t, "HEAD", "/v1/uploads/"+secret, nil, ""); h.Header.Get("Sfm-File-Id") != results[0].NodeID.String() {
		t.Errorf("HEAD = %d %v", h.StatusCode, h.Header)
	}
}

func TestFinishOfAnUnfinishedUploadIsAConflict(t *testing.T) {
	e := newEnv(t)
	secret := e.start(t, "a.txt", 10)
	e.send(t, secret, 0, "12345")
	if _, err := e.svc.Finish(e.ctx, secret); apperrCode(err) != "upload_incomplete" {
		t.Errorf("Finish = %v, want conflict upload_incomplete", err)
	}
	if _, err := e.svc.Finish(e.ctx, "unknown"); apperrCode(err) != "upload_not_found" {
		t.Errorf("Finish of an unknown secret = %v", err)
	}
}

func apperrCode(err error) string {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return ae.Code
	}
	return ""
}

func TestCleanupRemovesExpiredUploads(t *testing.T) {
	e := newEnv(t)
	unfinished := e.start(t, "u.txt", 10)
	e.send(t, unfinished, 0, "12345")
	finished := e.start(t, "f.txt", 3)
	res := e.send(t, finished, 0, "abc")
	fileID := res.Header.Get("Sfm-File-Id")

	// Within the TTL: only the leftover data of the finished upload goes.
	if _, err := e.svc.Cleanup(e.ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, finished)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("data of a finished upload must go: %v", err)
	}
	if _, err := os.Stat(filepath.Join(e.dir, unfinished)); err != nil {
		t.Errorf("an unfinished upload inside its TTL must stay: %v", err)
	}
	if h := e.do(t, "HEAD", "/v1/uploads/"+finished, nil, ""); h.Header.Get("Sfm-File-Id") != fileID {
		t.Errorf("the record of the finished upload must stay until it expires: %v", h.Header)
	}

	e.svc.Now = func() time.Time { return time.Now().Add(169 * time.Hour) }
	removed, err := e.svc.Cleanup(e.ctx)
	if err != nil || removed != 2 {
		t.Errorf("Cleanup after the TTL = %d, %v; want 2", removed, err)
	}
	for _, secret := range []string{unfinished, finished} {
		if h := e.do(t, "HEAD", "/v1/uploads/"+secret, nil, ""); h.StatusCode != 404 {
			t.Errorf("HEAD of an expired upload = %d", h.StatusCode)
		}
	}
	if entries, _ := os.ReadDir(e.dir); len(entries) != 0 {
		t.Errorf("upload directory still has %d entries", len(entries))
	}
	if _, err := e.files.File(e.ctx, e.user, uuid.MustParse(fileID)); err != nil {
		t.Errorf("the file itself stays: %v", err)
	}
}

func TestTusLogsHideTheSecret(t *testing.T) {
	e := newEnv(t)
	secret := e.start(t, "a.txt", 3)
	e.send(t, secret, 0, "abc")
	e.do(t, "HEAD", "/v1/uploads/"+secret, nil, "")
	if !strings.Contains(e.logs.String(), "UploadCreated") {
		t.Fatalf("the tus logs must reach the server's logger:\n%s", e.logs.String())
	}
	if strings.Contains(e.logs.String(), secret) {
		t.Errorf("the upload secret is in the logs:\n%s", e.logs.String())
	}
}

// Finish holds one connection for its transaction and must not need another: with a pool of one,
// an upload still finishes. (Asking the pool for a second connection inside the transaction made
// as many simultaneous finishes as the pool has connections wait for each other forever.)
func TestFinishWithAPoolOfOneConnection(t *testing.T) {
	e := newEnvDSN(t, "&pool_max_conns=1")
	secret := e.start(t, "a.txt", 5)
	ctx, cancel := context.WithTimeout(e.ctx, 10*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, "PATCH", e.srv.URL+"/v1/uploads/"+secret, strings.NewReader("hello"))
	req.Header.Set("Tus-Resumable", "1.0.0")
	req.Header.Set("Upload-Offset", "0")
	req.Header.Set("Content-Type", "application/offset+octet-stream")
	res, err := e.srv.Client().Do(req)
	if err != nil {
		t.Fatalf("the final PATCH did not answer: %v", err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusNoContent || res.Header.Get("Sfm-File-Id") == "" {
		t.Errorf("final PATCH = %d %v", res.StatusCode, res.Header)
	}
}

// A finish is not thrown away when the request that started it ends (a proxy timeout, a client
// that gave up, tusd cancelling the lock holder for a retry): it goes on, and a later call joins it.
func TestFinishGoesOnWhenItsRequestEnds(t *testing.T) {
	e := newEnv(t)
	var blocking atomic.Bool
	var runs atomic.Int32
	release := make(chan struct{})
	e.files.OnVersionCreated(func(context.Context, pgx.Tx, files.Node, files.Version) error {
		if !blocking.Load() {
			return errors.New("not yet")
		}
		runs.Add(1)
		<-release // stands for the time a very large file takes
		return nil
	})
	secret := e.start(t, "a.txt", 5)
	e.send(t, secret, 0, "hello") // every byte is there; this finish fails and the upload stays pending
	blocking.Store(true)

	ctx, cancel := context.WithCancel(e.ctx)
	first := make(chan error, 1)
	go func() {
		_, err := e.svc.Finish(ctx, secret)
		first <- err
	}()
	time.Sleep(300 * time.Millisecond)
	cancel()
	select {
	case err := <-first:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("Finish after its request ended = %v, want context.Canceled", err)
		}
	case <-time.After(5 * time.Second):
		close(release)
		t.Fatal("Finish did not return when its request ended")
	}

	type outcome struct {
		res upload.Result
		err error
	}
	second := make(chan outcome, 1)
	go func() {
		res, err := e.svc.Finish(e.ctx, secret)
		second <- outcome{res, err}
	}()
	time.Sleep(300 * time.Millisecond)
	close(release)
	select {
	case o := <-second:
		if o.err != nil || o.res.Size != 5 {
			t.Fatalf("the later Finish = %+v, %v", o.res, o.err)
		}
		if n := runs.Load(); n != 1 {
			t.Errorf("the version was created %d times; the later call must join the running finish", n)
		}
		if vs, err := e.files.Versions(e.ctx, e.user, o.res.NodeID); err != nil || len(vs) != 1 {
			t.Errorf("versions = %d, %v; want one", len(vs), err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the later Finish did not return")
	}
}

// A finished upload that cannot become a file (on_conflict fail with the name taken) is
// abandoned: its content must not stay in the blob store once the upload is deleted.
func TestRefusedUploadLeavesNoBlobBehind(t *testing.T) {
	e := newEnv(t)
	taken := e.start(t, "a.txt", 3)
	if res := e.send(t, taken, 0, "one"); res.StatusCode != http.StatusNoContent {
		t.Fatalf("first upload = %d", res.StatusCode)
	}
	meta := "name " + base64.StdEncoding.EncodeToString([]byte("a.txt")) + ",on_conflict " + base64.StdEncoding.EncodeToString([]byte("fail"))
	secret := e.startWith(t, 3, meta)
	if res := e.send(t, secret, 0, "two"); res.StatusCode != http.StatusConflict {
		t.Fatalf("refused upload = %d, want 409", res.StatusCode)
	}
	if res := e.do(t, "DELETE", "/v1/uploads/"+secret, nil, ""); res.StatusCode != http.StatusNoContent {
		t.Fatalf("DELETE = %d", res.StatusCode)
	}
	if _, err := e.files.PurgeExpired(e.ctx, time.Now().Add(time.Hour), 10); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256([]byte("two"))
	if _, found, _ := e.blobs.Stat(e.ctx, hex.EncodeToString(sum[:])); found {
		t.Error("the content of a refused, deleted upload is still in the blob store")
	}
}

// The upload secret is a credential: filesystem errors, which name the data file, must not
// carry it into the logs.
func TestFilesystemErrorsKeepTheSecretOutOfTheLogs(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes to read-only files")
	}
	e := newEnv(t)
	secret := e.start(t, "a.txt", 10)
	if err := os.Chmod(filepath.Join(e.dir, secret), 0o444); err != nil {
		t.Fatal(err)
	}
	if res := e.send(t, secret, 0, "12345"); res.StatusCode != http.StatusInternalServerError {
		t.Fatalf("PATCH into a read-only file = %d, want 500", res.StatusCode)
	}
	if strings.Contains(e.logs.String(), secret) {
		t.Errorf("the upload secret is in the logs:\n%s", e.logs.String())
	}
}

// Nor does an error that Finish returns, which the API logs.
func TestFinishErrorsKeepTheSecretOut(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads unreadable files")
	}
	e := newEnv(t)
	var failing atomic.Bool
	failing.Store(true)
	e.files.OnVersionCreated(func(context.Context, pgx.Tx, files.Node, files.Version) error {
		if failing.Load() {
			return errors.New("pipeline unavailable")
		}
		return nil
	})
	secret := e.start(t, "a.txt", 5)
	e.send(t, secret, 0, "hello") // complete, not finished
	failing.Store(false)
	_ = os.Remove(filepath.Join(e.dir, secret+".sha256")) // no hash kept: Finish must read the file
	if err := os.Chmod(filepath.Join(e.dir, secret), 0); err != nil {
		t.Fatal(err)
	}
	_, err := e.svc.Finish(e.ctx, secret)
	if err == nil {
		t.Fatal("Finish of an unreadable upload must fail")
	}
	if strings.Contains(err.Error(), secret) {
		t.Errorf("the error carries the upload secret: %v", err)
	}
}
