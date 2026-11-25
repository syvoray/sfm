// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi_test

import (
	"net/http"
	"net/url"
	"slices"
	"testing"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

func TestSpacesAndFolders(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	spaces := decode[gen.SpacePage](t, e.call("GET", "/v1/spaces", a.AccessToken, nil), 200)
	if len(spaces.Items) != 1 || spaces.Items[0].Kind != gen.Personal || spaces.Items[0].Role != gen.Owner ||
		spaces.Items[0].MetadataLanguage != "pt-BR" || spaces.NextCursor != nil {
		t.Fatalf("spaces = %+v", spaces)
	}
	root := spaces.Items[0].RootId
	docs := decode[gen.Node](t, e.call("POST", "/v1/folders", a.AccessToken, map[string]any{"parent_id": root, "name": "Docs"}), 201)
	if docs.Kind != gen.NodeKindFolder || docs.Name != "Docs" || *docs.ParentId != root || docs.Ancestors != nil || docs.TrashedAt != nil {
		t.Errorf("created = %+v", docs)
	}
	if code := problemCode(t, e.call("POST", "/v1/folders", a.AccessToken, map[string]any{"parent_id": root, "name": "DOCS"}), 409); code != "name_conflict" {
		t.Errorf("same name: code %q", code)
	}
	if code := problemCode(t, e.call("POST", "/v1/folders", a.AccessToken, map[string]any{"parent_id": root, "name": ".."}), 422); code != "invalid_name" {
		t.Errorf("name ..: code %q", code)
	}
	got := decode[gen.Node](t, e.call("GET", "/v1/nodes/"+docs.Id.String(), a.AccessToken, nil), 200)
	if got.Ancestors == nil || len(*got.Ancestors) != 1 || (*got.Ancestors)[0].Id != root {
		t.Errorf("GET node ancestors = %+v", got.Ancestors)
	}
	bob := e.addUser(a.AccessToken, "bob@example.com")
	if code := problemCode(t, e.call("GET", "/v1/nodes/"+docs.Id.String(), bob.AccessToken, nil), 404); code != "node_not_found" {
		t.Errorf("another user's folder: code %q", code)
	}
	if code := problemCode(t, e.call("GET", "/v1/nodes/not-a-uuid", a.AccessToken, nil), 400); code != "bad_request" {
		t.Errorf("malformed id: code %q", code)
	}
}

func childNames(t *testing.T, e *testEnv, token string, folder uuid.UUID, query string) ([]string, *string) {
	t.Helper()
	page := decode[gen.NodePage](t, e.call("GET", "/v1/nodes/"+folder.String()+"/children?"+query, token, nil), 200)
	var names []string
	for _, n := range page.Items {
		names = append(names, n.Name)
	}
	return names, page.NextCursor
}

func TestChildrenRoute(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	root := e.root(a.AccessToken)
	for _, n := range []string{"b", "a", "c"} {
		e.mkdir(a.AccessToken, root, n)
	}
	names, next := childNames(t, e, a.AccessToken, root, "limit=2")
	if !slices.Equal(names, []string{"a", "b"}) || next == nil {
		t.Fatalf("first page = %v, next %v", names, next)
	}
	names, next = childNames(t, e, a.AccessToken, root, "limit=2&cursor="+url.QueryEscape(*next))
	if !slices.Equal(names, []string{"c"}) || next != nil {
		t.Errorf("second page = %v, next %v", names, next)
	}
	if names, _ := childNames(t, e, a.AccessToken, root, "sort=recent"); !slices.Equal(names, []string{"c", "a", "b"}) {
		t.Errorf("recent = %v", names)
	}
	if code := problemCode(t, e.call("GET", "/v1/nodes/"+root.String()+"/children?sort=weird", a.AccessToken, nil), 422); code != "invalid_sort" {
		t.Errorf("unknown sort: code %q", code)
	}
	if code := problemCode(t, e.call("GET", "/v1/nodes/"+root.String()+"/children?limit=0", a.AccessToken, nil), 422); code != "invalid_limit" {
		t.Errorf("limit 0: code %q", code)
	}
}

func TestRenameMoveCopyTrashRestorePurgeRoutes(t *testing.T) {
	e := newTestEnv(t)
	a := e.setup()
	tok := a.AccessToken
	root := e.root(tok)
	docs := e.mkdir(tok, root, "Docs")
	archive := e.mkdir(tok, root, "Archive")

	if n := decode[gen.Node](t, e.call("PATCH", "/v1/nodes/"+docs.String(), tok, map[string]any{"name": "Documents"}), 200); n.Name != "Documents" {
		t.Errorf("rename = %+v", n)
	}
	if n := decode[gen.Node](t, e.call("PATCH", "/v1/nodes/"+docs.String(), tok, map[string]any{"parent_id": archive}), 200); *n.ParentId != archive {
		t.Errorf("move = %+v", n)
	}
	if code := problemCode(t, e.call("PATCH", "/v1/nodes/"+docs.String(), tok, map[string]any{}), 422); code != "nothing_to_change" {
		t.Errorf("empty patch: code %q", code)
	}
	if code := problemCode(t, e.call("PATCH", "/v1/nodes/"+archive.String(), tok, map[string]any{"parent_id": docs}), 422); code != "move_into_itself" {
		t.Errorf("move into a descendant: code %q", code)
	}

	cp := decode[gen.Node](t, e.call("POST", "/v1/nodes/"+docs.String()+"/copy", tok, map[string]any{"parent_id": root}), 201)
	if cp.Name != "Documents" || cp.Id == docs {
		t.Errorf("copy = %+v", cp)
	}
	if cp2 := decode[gen.Node](t, e.call("POST", "/v1/nodes/"+docs.String()+"/copy", tok, map[string]any{"parent_id": root}), 201); cp2.Name != "Documents (2)" {
		t.Errorf("second copy = %q, want Documents (2)", cp2.Name)
	}
	if code := problemCode(t, e.call("POST", "/v1/nodes/"+docs.String()+"/copy", tok, map[string]any{"parent_id": root, "on_conflict": "fail"}), 409); code != "name_conflict" {
		t.Errorf("copy with fail: code %q", code)
	}

	if rec := e.call("DELETE", "/v1/nodes/"+cp.Id.String(), tok, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("trash = %d", rec.Code)
	}
	trash := decode[gen.NodePage](t, e.call("GET", "/v1/trash", tok, nil), 200)
	if len(trash.Items) != 1 || trash.Items[0].Id != cp.Id || trash.Items[0].TrashedAt == nil {
		t.Errorf("trash = %+v", trash)
	}
	if code := problemCode(t, e.call("GET", "/v1/nodes/"+cp.Id.String()+"/children", tok, nil), 404); code != "node_not_found" {
		t.Errorf("children of a trashed folder: code %q", code)
	}
	if r := decode[gen.Node](t, e.call("POST", "/v1/nodes/"+cp.Id.String()+"/restore", tok, nil), 200); r.TrashedAt != nil {
		t.Errorf("restored = %+v", r)
	}
	if code := problemCode(t, e.call("DELETE", "/v1/trash/"+cp.Id.String(), tok, nil), 409); code != "not_trashed" {
		t.Errorf("purge a live node: code %q", code)
	}
	e.call("DELETE", "/v1/nodes/"+cp.Id.String(), tok, nil)
	if rec := e.call("DELETE", "/v1/trash/"+cp.Id.String(), tok, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("purge = %d", rec.Code)
	}
	if code := problemCode(t, e.call("GET", "/v1/nodes/"+cp.Id.String(), tok, nil), 404); code != "node_not_found" {
		t.Errorf("purged node: code %q", code)
	}
}
