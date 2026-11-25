// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi_test

import (
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

func TestGetFileAndVersionsRoutes(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	docs := e.mkdir(a.AccessToken, e.root(a.AccessToken), "Docs")
	id := e.putFile(a.User.Id, docs, "contract.pdf", "%PDF-1.7 one")
	e.putFile(a.User.Id, docs, "contract.pdf", "%PDF-1.7 two")

	f := decode[gen.File](t, e.call("GET", "/v1/files/"+id.String(), a.AccessToken, nil), 200)
	if f.Name != "contract.pdf" || f.Path != "/Docs/contract.pdf" || f.VersionNo != 2 || f.Size != 12 ||
		f.Mime != "application/pdf" || f.MediaKind != nil || f.Category != nil || f.Favorite || len(f.Tags) != 0 ||
		!strings.HasPrefix(f.ContentUrl, "/v1/files/"+id.String()+"/content?t=") {
		t.Errorf("file = %+v", f)
	}
	vs := decode[gen.FileVersionPage](t, e.call("GET", "/v1/files/"+id.String()+"/versions", a.AccessToken, nil), 200)
	if len(vs.Items) != 2 || vs.Items[0].VersionNo != 2 || !vs.Items[0].Current || vs.Items[1].Current || vs.NextCursor != nil {
		t.Fatalf("versions = %+v", vs)
	}
	old := vs.Items[1]
	r := decode[gen.File](t, e.call("POST", "/v1/files/"+id.String()+"/versions/"+old.Id.String()+"/restore", a.AccessToken, nil), 200)
	if r.VersionNo != 3 || r.Sha256 != old.Sha256 {
		t.Errorf("restored = %+v", r)
	}
	if code := problemCode(t, e.call("GET", "/v1/files/"+docs.String(), a.AccessToken, nil), 404); code != "file_not_found" {
		t.Errorf("a folder as a file: code %q", code)
	}
	bob := e.addUser(a.AccessToken, "bob@example.com")
	if code := problemCode(t, e.call("GET", "/v1/files/"+id.String(), bob.AccessToken, nil), 404); code != "file_not_found" {
		t.Errorf("another user's file: code %q", code)
	}
}

func fileNames(t *testing.T, e *testEnv, token, query string) []string {
	t.Helper()
	page := decode[gen.FilePage](t, e.call("GET", "/v1/files?"+query, token, nil), 200)
	var names []string
	for _, f := range page.Items {
		names = append(names, f.Name)
	}
	return names
}

func TestListFilesTagsAndFavoritesRoutes(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	tok := a.AccessToken
	root := e.root(tok)
	pdf := e.putFile(a.User.Id, root, "a.pdf", "%PDF-1.7")
	e.putFile(a.User.Id, root, "b.png", "\x89PNG\r\n\x1a\n")
	txt := e.putFile(a.User.Id, root, "c.txt", "c")

	tagged := decode[gen.File](t, e.call("PUT", "/v1/files/"+pdf.String()+"/tags", tok, map[string]any{
		"tags": []map[string]any{{"name": "Aluguel"}, {"name": "2023"}},
	}), 200)
	if len(tagged.Tags) != 2 || tagged.Tags[0].Name != "2023" || tagged.Tags[1].Source != gen.TagSourceUser {
		t.Errorf("tags = %+v", tagged.Tags)
	}
	if rec := e.call("PUT", "/v1/files/"+txt.String()+"/favorite", tok, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("favorite = %d", rec.Code)
	}
	if f := decode[gen.File](t, e.call("GET", "/v1/files/"+txt.String(), tok, nil), 200); !f.Favorite {
		t.Error("favorite not shown")
	}

	cases := map[string][]string{
		"":                 {"c.txt", "b.png", "a.pdf"},
		"sort=name":        {"a.pdf", "b.png", "c.txt"},
		"favorite=true":    {"c.txt"},
		"tag=aluguel":      {"a.pdf"},
		"media_kind=image": nil, // nothing is probed in this plan
	}
	for q, want := range cases {
		if got := fileNames(t, e, tok, q); !slices.Equal(got, want) {
			t.Errorf("GET /v1/files?%s = %v, want %v", q, got, want)
		}
	}
	if code := problemCode(t, e.call("GET", "/v1/files?media_kind=sound", tok, nil), 422); code != "invalid_media_kind" {
		t.Errorf("unknown media kind: code %q", code)
	}

	tags := decode[gen.TagCountPage](t, e.call("GET", "/v1/tags", tok, nil), 200)
	if len(tags.Items) != 2 || tags.Items[0] != (gen.TagCount{Name: "2023", Files: 1}) || tags.Items[1].Name != "Aluguel" {
		t.Errorf("catalogue = %+v", tags.Items)
	}
	if tc := decode[gen.TagCount](t, e.call("POST", "/v1/tags", tok, map[string]any{"name": "Casa"}), 201); tc != (gen.TagCount{Name: "Casa"}) {
		t.Errorf("new tag = %+v", tc)
	}
	if tc := decode[gen.TagCount](t, e.call("POST", "/v1/tags", tok, map[string]any{"name": "casa"}), 200); tc.Name != "Casa" {
		t.Errorf("existing tag = %+v", tc)
	}
	if page := decode[gen.TagCountPage](t, e.call("GET", "/v1/tags?q=c", tok, nil), 200); len(page.Items) != 1 || page.Items[0].Name != "Casa" {
		t.Errorf("prefix c = %+v", page.Items)
	}

	if rec := e.call("DELETE", "/v1/files/"+txt.String()+"/favorite", tok, nil); rec.Code != http.StatusNoContent {
		t.Errorf("unfavorite = %d", rec.Code)
	}
	bob := e.addUser(tok, "bob@example.com")
	if code := problemCode(t, e.call("PUT", "/v1/files/"+pdf.String()+"/favorite", bob.AccessToken, nil), 404); code != "node_not_found" {
		t.Errorf("bob favorites alice's file: code %q", code)
	}
}

// The apps list a folder in one call: each file entry carries what GET /v1/files/{id} returns.
func TestChildrenListingCarriesTheFile(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	tok := a.AccessToken
	root := e.root(tok)
	docs := e.mkdir(tok, root, "Docs")
	id := e.putFile(a.User.Id, root, "a.pdf", "%PDF-1.7 aaaa")
	if rec := e.call("PUT", "/v1/files/"+id.String()+"/favorite", tok, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("favorite = %d", rec.Code)
	}
	page := decode[gen.NodePage](t, e.checked("GET", "/v1/nodes/"+root.String()+"/children", tok, nil), 200)
	if len(page.Items) != 2 || page.Items[0].Id != docs || page.Items[0].File != nil {
		t.Fatalf("children = %+v", page.Items)
	}
	want := decode[gen.File](t, e.call("GET", "/v1/files/"+id.String(), tok, nil), 200)
	f := page.Items[1].File
	if f == nil || f.Id != id || f.Name != want.Name || f.Path != want.Path || f.Size != want.Size || f.Sha256 != want.Sha256 ||
		f.VersionId != want.VersionId || f.Mime != want.Mime || !f.Favorite || !strings.HasPrefix(f.ContentUrl, "/v1/files/"+id.String()+"/content?t=") {
		t.Errorf("file in the listing = %+v, want %+v", f, want)
	}
	if n := decode[gen.Node](t, e.call("GET", "/v1/nodes/"+id.String(), tok, nil), 200); n.File != nil {
		t.Errorf("GET /v1/nodes/{id} must not carry file: %+v", n.File)
	}
}

func TestServerInfoAdvertisesFiles(t *testing.T) {
	e := newTestEnv(t)
	rec := e.checked("GET", "/v1/server-info", "", nil)
	info := decode[gen.ServerInfo](t, rec, 200)
	if !slices.Contains(info.Features, "files") || info.Limits["max_upload_bytes"] != 1<<20 {
		t.Errorf("server-info = %+v", info)
	}
}
