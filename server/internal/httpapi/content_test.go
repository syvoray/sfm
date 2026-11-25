// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

// get sends a GET (or HEAD) with optional bearer token and extra headers.
func (e *testEnv) get(method, target, token string, header map[string]string) *httptest.ResponseRecorder {
	req := request(method, target, token, nil)
	for k, v := range header {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

const pdfBody = "%PDF-1.7 0123456789"

func TestContentWithBearerRangeAndETag(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	id := e.putFile(a.User.Id, e.root(a.AccessToken), "relatório final.pdf", pdfBody)
	f := decode[gen.File](t, e.call("GET", "/v1/files/"+id.String(), a.AccessToken, nil), 200)
	path := "/v1/files/" + id.String() + "/content"

	rec := e.get("GET", path, a.AccessToken, nil)
	if rec.Code != 200 || rec.Body.String() != pdfBody {
		t.Fatalf("GET = %d %q", rec.Code, rec.Body.String())
	}
	h := rec.Header()
	if h.Get("Content-Type") != "application/pdf" || h.Get("ETag") != `"`+f.Sha256+`"` || h.Get("Accept-Ranges") != "bytes" ||
		h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Cache-Control") != "private, no-cache" {
		t.Errorf("headers = %v", h)
	}
	if got := h.Get("Content-Disposition"); got != "inline; filename*=utf-8''relat%C3%B3rio%20final.pdf" {
		t.Errorf("Content-Disposition = %q", got)
	}
	if got := e.get("GET", path+"?download=true", a.AccessToken, nil).Header().Get("Content-Disposition"); got != "attachment; filename*=utf-8''relat%C3%B3rio%20final.pdf" {
		t.Errorf("download Content-Disposition = %q", got)
	}

	if r := e.get("GET", path, a.AccessToken, map[string]string{"Range": "bytes=0-4"}); r.Code != 206 || r.Body.String() != "%PDF-" ||
		r.Header().Get("Content-Range") != "bytes 0-4/19" {
		t.Errorf("Range = %d %q %q", r.Code, r.Body.String(), r.Header().Get("Content-Range"))
	}
	if r := e.get("GET", path, a.AccessToken, map[string]string{"Range": "bytes=100-"}); r.Code != http.StatusRequestedRangeNotSatisfiable ||
		r.Header().Get("Content-Range") != "bytes */19" {
		t.Errorf("Range past the end = %d %q", r.Code, r.Header().Get("Content-Range"))
	}
	if r := e.get("GET", path, a.AccessToken, map[string]string{"If-None-Match": `"` + f.Sha256 + `"`}); r.Code != http.StatusNotModified {
		t.Errorf("If-None-Match = %d", r.Code)
	}
	if r := e.get("HEAD", path, a.AccessToken, nil); r.Code != 200 || r.Body.Len() != 0 || r.Header().Get("Content-Length") != "19" {
		t.Errorf("HEAD = %d, body %d bytes, Content-Length %q", r.Code, r.Body.Len(), r.Header().Get("Content-Length"))
	}
}

func TestContentURLWorksWithoutBearerForItsVersionOnly(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	root := e.root(a.AccessToken)
	id := e.putFile(a.User.Id, root, "a.txt", "first")
	f1 := decode[gen.File](t, e.call("GET", "/v1/files/"+id.String(), a.AccessToken, nil), 200)
	e.putFile(a.User.Id, root, "a.txt", "second") // version 2

	if r := e.get("GET", f1.ContentUrl, "", nil); r.Code != 200 || r.Body.String() != "first" {
		t.Errorf("signed URL of version 1 = %d %q; it keeps serving the version it was issued for", r.Code, r.Body.String())
	}
	vs := decode[gen.FileVersionPage](t, e.call("GET", "/v1/files/"+id.String()+"/versions", a.AccessToken, nil), 200)
	if code := problemCode(t, e.get("GET", f1.ContentUrl+"&version="+vs.Items[0].Id.String(), "", nil), 404); code != "version_not_found" {
		t.Errorf("signed URL asked for another version: code %q", code)
	}
	if r := e.get("GET", "/v1/files/"+id.String()+"/content?version="+vs.Items[1].Id.String(), a.AccessToken, nil); r.Body.String() != "first" {
		t.Errorf("bearer with ?version = %q", r.Body.String())
	}
	if code := problemCode(t, e.get("GET", "/v1/files/"+id.String()+"/content", "", nil), 401); code != "unauthenticated" {
		t.Errorf("no credential: code %q", code)
	}
	other := e.putFile(a.User.Id, root, "b.txt", "b")
	if code := problemCode(t, e.get("GET", "/v1/files/"+other.String()+"/content?t="+f1.ContentUrl[len("/v1/files/"+id.String()+"/content?t="):], "", nil), 401); code != "unauthenticated" {
		t.Errorf("token of another file: code %q", code)
	}
	// A valid token for this node whose version slot holds another id (P05 signs voice-note ids there).
	notAVersion := e.signer.Token(a.User.Id, id, uuid.MustParse("018f3b5e-7c1a-7000-8000-0000000000e5"))
	if code := problemCode(t, e.get("GET", "/v1/files/"+id.String()+"/content?t="+notAVersion, "", nil), 404); code != "version_not_found" {
		t.Errorf("token whose id is not a version of the file: code %q", code)
	}
}

func TestContentIsHiddenFromOtherUsersAndAfterTrash(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	id := e.putFile(a.User.Id, e.root(a.AccessToken), "a.txt", "secret")
	f := decode[gen.File](t, e.call("GET", "/v1/files/"+id.String(), a.AccessToken, nil), 200)
	bob := e.addUser(a.AccessToken, "bob@example.com")
	if code := problemCode(t, e.get("GET", "/v1/files/"+id.String()+"/content", bob.AccessToken, nil), 404); code != "file_not_found" {
		t.Errorf("bob: code %q", code)
	}
	if rec := e.call("DELETE", "/v1/nodes/"+id.String(), a.AccessToken, nil); rec.Code != 204 {
		t.Fatal(rec.Code)
	}
	if code := problemCode(t, e.get("GET", f.ContentUrl, "", nil), 404); code != "file_not_found" {
		t.Errorf("trashed file through its signed URL: code %q", code)
	}
	e.call("POST", "/v1/nodes/"+id.String()+"/restore", a.AccessToken, nil)
	if r := e.get("GET", f.ContentUrl, "", nil); r.Code != 200 || r.Body.String() != "secret" {
		t.Errorf("restored file through its signed URL = %d %q", r.Code, r.Body.String())
	}
}

// Disabling a user ends their sessions at once; their content links must stop working too,
// not keep serving files until they expire.
func TestContentURLsOfADisabledUserStopWorking(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	bob := e.addUser(a.AccessToken, "bob@example.com")
	id := e.putFile(bob.User.Id, e.root(bob.AccessToken), "b.txt", "bob's")
	f := decode[gen.File](t, e.call("GET", "/v1/files/"+id.String(), bob.AccessToken, nil), 200)
	if rec := e.call("PATCH", "/v1/admin/users/"+bob.User.Id.String(), a.AccessToken, map[string]any{"disabled": true}); rec.Code != 200 {
		t.Fatalf("disable = %d", rec.Code)
	}
	if code := problemCode(t, e.get("GET", f.ContentUrl, "", nil), 404); code != "file_not_found" {
		t.Errorf("content link of a disabled user: code %q, want file_not_found", code)
	}
}
