// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi_test

import (
	"net/url"
	"testing"

	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

func TestAdminManagesUsers(t *testing.T) {
	e := newTestEnv(t)
	admin := e.setup()
	created := decode[gen.User](t, e.call("POST", "/v1/admin/users", admin.AccessToken, map[string]any{
		"email": "Bob@Example.com", "name": "Bob", "password": "12345678", "role": "user",
	}), 201)
	if created.Email != "bob@example.com" || created.Role != gen.UserRoleUser || created.Locale != "pt-BR" || created.Disabled {
		t.Errorf("created = %+v; the locale defaults to the admin's", created)
	}
	bob := e.login("bob@example.com", "12345678")
	if code := problemCode(t, e.call("GET", "/v1/admin/users", bob.AccessToken, nil), 403); code != "forbidden" {
		t.Errorf("a plain user lists users: code %q", code)
	}

	page := decode[gen.UserPage](t, e.call("GET", "/v1/admin/users?limit=1", admin.AccessToken, nil), 200)
	if len(page.Items) != 1 || page.Items[0].Email != "admin@example.com" || page.NextCursor == nil {
		t.Fatalf("first page = %+v", page)
	}
	page = decode[gen.UserPage](t, e.call("GET", "/v1/admin/users?limit=1&cursor="+url.QueryEscape(*page.NextCursor), admin.AccessToken, nil), 200)
	if len(page.Items) != 1 || page.Items[0].Email != "bob@example.com" || page.NextCursor != nil {
		t.Errorf("second page = %+v", page)
	}
	if code := problemCode(t, e.call("GET", "/v1/admin/users?limit=500", admin.AccessToken, nil), 422); code != "invalid_limit" {
		t.Errorf("limit 500: code %q", code)
	}

	upd := decode[gen.User](t, e.call("PATCH", "/v1/admin/users/"+created.Id.String(), admin.AccessToken, map[string]any{"disabled": true}), 200)
	if !upd.Disabled {
		t.Errorf("updated = %+v", upd)
	}
	if rec := e.call("GET", "/v1/me", bob.AccessToken, nil); rec.Code != 401 {
		t.Errorf("a disabled user's token still works: %d", rec.Code)
	}
	if code := problemCode(t, e.call("PATCH", "/v1/admin/users/"+admin.User.Id.String(), admin.AccessToken, map[string]any{"role": "user"}), 409); code != "last_admin" {
		t.Errorf("demote the last admin: code %q", code)
	}
	dup := map[string]any{"email": "BOB@example.com", "name": "B", "password": "12345678", "role": "user"}
	if code := problemCode(t, e.call("POST", "/v1/admin/users", admin.AccessToken, dup), 409); code != "email_taken" {
		t.Errorf("duplicate email: code %q", code)
	}
	weak := map[string]any{"email": "c@example.com", "name": "C", "password": "short", "role": "user"}
	if code := problemCode(t, e.call("POST", "/v1/admin/users", admin.AccessToken, weak), 422); code != "invalid_password" {
		t.Errorf("short password: code %q", code)
	}
}
