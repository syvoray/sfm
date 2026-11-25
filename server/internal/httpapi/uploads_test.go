// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi_test

import (
	"bytes"
	"encoding/base64"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/httpapi"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

func tusMeta(m map[string]string) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+" "+base64.StdEncoding.EncodeToString([]byte(m[k])))
	}
	return strings.Join(parts, ",")
}

// tus sends one tus request to srv and returns the response with its body read.
func tus(t *testing.T, srv *httptest.Server, method, path string, header map[string]string, body string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Tus-Resumable", "1.0.0")
	for k, v := range header {
		req.Header.Set(k, v)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func create(t *testing.T, srv *httptest.Server, token string, length int, meta map[string]string) (*http.Response, string) {
	t.Helper()
	h := map[string]string{"Upload-Length": strconv.Itoa(length), "Upload-Metadata": tusMeta(meta)}
	if token != "" {
		h["Authorization"] = "Bearer " + token
	}
	return tus(t, srv, "POST", "/v1/uploads", h, "")
}

func patch(t *testing.T, srv *httptest.Server, loc string, offset int, chunk string) (*http.Response, string) {
	t.Helper()
	return tus(t, srv, "PATCH", loc, map[string]string{
		"Upload-Offset": strconv.Itoa(offset), "Content-Type": "application/offset+octet-stream",
	}, chunk)
}

// sendFile creates an upload and sends all of content in one PATCH; it returns the final response.
func sendFile(t *testing.T, srv *httptest.Server, token, content string, meta map[string]string) (*http.Response, string, string) {
	t.Helper()
	res, body := create(t, srv, token, len(content), meta)
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("create = %d %s", res.StatusCode, body)
	}
	loc := res.Header.Get("Location")
	res, body = patch(t, srv, loc, 0, content)
	return res, body, loc
}

func TestUploadCreatesAFile(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	srv := e.server()
	docs := e.mkdir(a.AccessToken, e.root(a.AccessToken), "Docs")
	content := "hello, resumable world"

	res, body := create(t, srv, a.AccessToken, len(content), map[string]string{
		"name": "hello.txt", "parent_id": docs.String(), "client_mtime": "2023-05-01T10:00:00Z",
	})
	loc := res.Header.Get("Location")
	if res.StatusCode != http.StatusCreated || !strings.HasPrefix(loc, "/v1/uploads/") || len(loc) < len("/v1/uploads/")+43 {
		t.Fatalf("create = %d %q %s", res.StatusCode, loc, body)
	}
	// From here on the URL is the credential: no Authorization header.
	if r, _ := patch(t, srv, loc, 0, content[:5]); r.StatusCode != http.StatusNoContent || r.Header.Get("Upload-Offset") != "5" || r.Header.Get("Sfm-File-Id") != "" {
		t.Fatalf("first chunk = %d, offset %q", r.StatusCode, r.Header.Get("Upload-Offset"))
	}
	if h, _ := tus(t, srv, "HEAD", loc, nil, ""); h.Header.Get("Upload-Offset") != "5" || h.Header.Get("Upload-Length") != strconv.Itoa(len(content)) {
		t.Errorf("HEAD after the first chunk: offset %q, length %q", h.Header.Get("Upload-Offset"), h.Header.Get("Upload-Length"))
	}
	r, body := patch(t, srv, loc, 5, content[5:])
	id := r.Header.Get("Sfm-File-Id")
	if r.StatusCode != http.StatusNoContent || id == "" || r.Header.Get("Sfm-Version-Id") == "" {
		t.Fatalf("last chunk = %d, file %q: %s", r.StatusCode, id, body)
	}
	f := decode[gen.File](t, e.call("GET", "/v1/files/"+id, a.AccessToken, nil), 200)
	if f.Name != "hello.txt" || f.Path != "/Docs/hello.txt" || f.Size != int64(len(content)) || f.Mime != "text/plain; charset=utf-8" ||
		f.ClientMtime == nil || !f.ClientMtime.Equal(time.Date(2023, 5, 1, 10, 0, 0, 0, time.UTC)) {
		t.Errorf("file = %+v", f)
	}
	vs := decode[gen.FileVersionPage](t, e.call("GET", "/v1/files/"+id+"/versions", a.AccessToken, nil), 200)
	if vs.Items[0].Device != "test" {
		t.Errorf("device = %q, want the name of the session that created the upload", vs.Items[0].Device)
	}
	if got := e.get("GET", f.ContentUrl, "", nil).Body.String(); got != content {
		t.Errorf("content = %q", got)
	}
}

func TestUploadNeedsABearerTokenToStart(t *testing.T) {
	e := newTestEnv(t)
	e.setup()
	srv := e.server()
	res, body := create(t, srv, "", 3, map[string]string{"name": "a.txt"})
	if res.StatusCode != 401 || res.Header.Get("Content-Type") != "application/problem+json" || !strings.Contains(body, `"code":"unauthenticated"`) {
		t.Errorf("create without a token = %d %q %s", res.StatusCode, res.Header.Get("Content-Type"), body)
	}
	if h, _ := tus(t, srv, "HEAD", "/v1/uploads/AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", nil, ""); h.StatusCode != 404 {
		t.Errorf("HEAD of an unknown upload = %d", h.StatusCode)
	}
}

func TestUploadMetadataIsChecked(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	bob := e.addUser(a.AccessToken, "bob@example.com")
	bobsFolder := e.mkdir(bob.AccessToken, e.root(bob.AccessToken), "Mine")
	srv := e.server()
	cases := []struct {
		meta   map[string]string
		status int
		code   string
	}{
		{map[string]string{}, 422, "invalid_name"},
		{map[string]string{"name": "a/b"}, 422, "invalid_name"},
		{map[string]string{"name": "a.txt", "on_conflict": "replace"}, 422, "invalid_on_conflict"},
		{map[string]string{"name": "a.txt", "parent_id": "nope"}, 422, "invalid_parent_id"},
		{map[string]string{"name": "a.txt", "client_mtime": "yesterday"}, 422, "invalid_client_mtime"},
		{map[string]string{"name": "a.txt", "parent_id": bobsFolder.String()}, 404, "node_not_found"},
	}
	for _, tc := range cases {
		res, body := create(t, srv, a.AccessToken, 3, tc.meta)
		if res.StatusCode != tc.status || !strings.Contains(body, `"code":"`+tc.code+`"`) {
			t.Errorf("metadata %v: %d %s, want %d %s", tc.meta, res.StatusCode, body, tc.status, tc.code)
		}
	}
	if res, _ := create(t, srv, a.AccessToken, 1<<20+1, map[string]string{"name": "big.bin"}); res.StatusCode != http.StatusRequestEntityTooLarge {
		t.Errorf("Upload-Length above the limit = %d, want 413", res.StatusCode)
	}
	if res, _ := create(t, srv, a.AccessToken, 3, map[string]string{"filename": "legacy.txt"}); res.StatusCode != http.StatusCreated {
		t.Errorf("filename instead of name = %d", res.StatusCode)
	}
}

func TestUploadConflictPolicies(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	srv := e.server()
	first, _, _ := sendFile(t, srv, a.AccessToken, "one", map[string]string{"name": "a.txt"})
	id := first.Header.Get("Sfm-File-Id")

	again, _, _ := sendFile(t, srv, a.AccessToken, "two", map[string]string{"name": "A.TXT"})
	if again.Header.Get("Sfm-File-Id") != id {
		t.Errorf("version (default): file %q, want %q", again.Header.Get("Sfm-File-Id"), id)
	}
	renamed, _, _ := sendFile(t, srv, a.AccessToken, "three", map[string]string{"name": "a.txt", "on_conflict": "rename"})
	if f := decode[gen.File](t, e.call("GET", "/v1/files/"+renamed.Header.Get("Sfm-File-Id"), a.AccessToken, nil), 200); f.Name != "a (2).txt" {
		t.Errorf("rename: %q", f.Name)
	}
	failed, body, loc := sendFile(t, srv, a.AccessToken, "four", map[string]string{"name": "a.txt", "on_conflict": "fail"})
	if failed.StatusCode != 409 || !strings.Contains(body, `"code":"name_conflict"`) {
		t.Errorf("fail: %d %s", failed.StatusCode, body)
	}
	if h, body := tus(t, srv, "HEAD", loc, nil, ""); h.StatusCode != 409 || !strings.Contains(body+h.Header.Get("Content-Type"), "problem") {
		t.Errorf("HEAD of the refused upload = %d; the same answer as the PATCH", h.StatusCode)
	}
	if d, _ := tus(t, srv, "DELETE", loc, nil, ""); d.StatusCode != http.StatusNoContent {
		t.Errorf("DELETE of the refused upload = %d", d.StatusCode)
	}
	if h, _ := tus(t, srv, "HEAD", loc, nil, ""); h.StatusCode != 404 {
		t.Errorf("HEAD after DELETE = %d", h.StatusCode)
	}
}

func TestRetryAfterCompletionGetsSameFile(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	srv := e.server()
	done, _, loc := sendFile(t, srv, a.AccessToken, "payload", map[string]string{"name": "p.txt"})
	id, vid := done.Header.Get("Sfm-File-Id"), done.Header.Get("Sfm-Version-Id")
	if id == "" {
		t.Fatal("no file")
	}
	if _, err := e.uploads.Cleanup(t.Context()); err != nil { // the temporary data of finished uploads goes away
		t.Fatal(err)
	}
	h, _ := tus(t, srv, "HEAD", loc, nil, "")
	if h.StatusCode != 200 || h.Header.Get("Upload-Offset") != "7" || h.Header.Get("Upload-Length") != "7" ||
		h.Header.Get("Sfm-File-Id") != id || h.Header.Get("Sfm-Version-Id") != vid {
		t.Errorf("HEAD after completion = %d %v", h.StatusCode, h.Header)
	}
	p, _ := patch(t, srv, loc, 7, "")
	if p.StatusCode != http.StatusNoContent || p.Header.Get("Sfm-File-Id") != id || p.Header.Get("Upload-Offset") != "7" {
		t.Errorf("repeated final PATCH = %d %v", p.StatusCode, p.Header)
	}
	if p, _ := patch(t, srv, loc, 0, "x"); p.StatusCode != http.StatusConflict {
		t.Errorf("PATCH at another offset = %d, want 409", p.StatusCode)
	}
	vs := decode[gen.FileVersionPage](t, e.call("GET", "/v1/files/"+id+"/versions", a.AccessToken, nil), 200)
	if len(vs.Items) != 1 {
		t.Errorf("versions = %d; retrying must not add versions", len(vs.Items))
	}
}

func TestEmptyFileUpload(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	srv := e.server()
	res, body := create(t, srv, a.AccessToken, 0, map[string]string{"name": "empty.txt"})
	if res.StatusCode != http.StatusCreated || res.Header.Get("Sfm-File-Id") == "" {
		t.Errorf("an empty upload is finished by its creation: %d %v %s", res.StatusCode, res.Header, body)
	}
}

func TestAccessLogHidesTheUploadSecret(t *testing.T) {
	var logs bytes.Buffer
	e := newTestEnv(t, func(d *httpapi.Deps) {
		d.Logger = slog.New(slog.NewJSONHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	})
	a := e.setup()
	srv := e.server()
	_, _, loc := sendFile(t, srv, a.AccessToken, "abc", map[string]string{"name": "s.txt"})
	secret := strings.TrimPrefix(loc, "/v1/uploads/")
	if strings.Contains(logs.String(), secret) {
		t.Errorf("the upload secret is in the logs:\n%s", logs.String())
	}
	if !strings.Contains(logs.String(), `"path":"/v1/uploads/{upload_id}"`) {
		t.Errorf("the access log must show the route instead of the path:\n%s", logs.String())
	}
}

// The tus operations are raw: their contract cases read api/openapi.yaml (Task 14's helper).
func TestUploadRoutesMatchContract(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	srv := e.server()
	check := func(res *http.Response, body string) {
		t.Helper()
		rec := httptest.NewRecorder()
		maps.Copy(rec.Header(), res.Header)
		rec.WriteHeader(res.StatusCode)
		_, _ = rec.WriteString(body)
		assertMatchesFileContract(t, res.Request, rec)
	}
	created, body := create(t, srv, a.AccessToken, 5, map[string]string{"name": "c.txt"})
	if created.StatusCode != http.StatusCreated {
		t.Fatalf("create = %d %s", created.StatusCode, body)
	}
	check(created, body)
	check(patch(t, srv, created.Header.Get("Location"), 0, "hello")) // 204 with Sfm-File-Id
	check(create(t, srv, "", 5, map[string]string{"name": "d.txt"})) // 401 problem
}

// A method no upload route takes (GET) matches no pattern: the secret must stay out of the log too.
func TestAccessLogHidesTheSecretOfAnUnmatchedUploadRequest(t *testing.T) {
	var logs bytes.Buffer
	e := newTestEnv(t, func(d *httpapi.Deps) { d.Logger = slog.New(slog.NewJSONHandler(&logs, nil)) })
	const secret = "s3cr3t-upload-id-0123456789abcdefghijklmnopq"
	if rec := e.call("GET", "/v1/uploads/"+secret, "", nil); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET on an upload URL = %d, want 405", rec.Code)
	}
	if strings.Contains(logs.String(), secret) {
		t.Errorf("the upload secret is in the logs:\n%s", logs.String())
	}
}
