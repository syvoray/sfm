// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package cli

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

// withStdin makes the admin commands read s as their standard input.
func withStdin(t *testing.T, s string) {
	t.Helper()
	stdin = strings.NewReader(s)
	t.Cleanup(func() { stdin = os.Stdin })
}

func TestAdminUserCreate(t *testing.T) {
	env := map[string]string{
		"SFM_DATABASE_URL": pgtest.NewDatabase(t), "SFM_SECRET_KEY": testSecretKey, "SFM_DATA_DIR": t.TempDir(),
	}
	withStdin(t, "correct horse battery staple\n")
	code, out, errs := run(t, context.Background(), env,
		"admin", "user", "create", "--email", "Root@Example.com", "--name", "Root", "--role", "admin")
	if code != 0 || !strings.HasPrefix(out, "created user ") || !strings.Contains(out, "root@example.com (admin)") {
		t.Fatalf("code = %d, stdout = %q, stderr = %q", code, out, errs)
	}

	env["SFM_HTTP_ADDR"] = freeAddr(t)
	stop := startServe(t, env)
	defer stop()
	base := "http://" + env["SFM_HTTP_ADDR"]
	if code, body := getJSON(t, base+"/v1/setup"); code != 200 || body["needed"] != false {
		t.Errorf("setup status = %d %v; a user created by the CLI ends the setup", code, body)
	}
	status, s := postJSON(t, base+"/v1/auth/login", "",
		`{"email":"root@example.com","password":"correct horse battery staple","device_name":"t","platform":"cli"}`)
	if status != 200 || s["access_token"] == "" {
		t.Errorf("login = %d %v", status, s)
	}
}

func TestAdminUserCreateErrors(t *testing.T) {
	env := map[string]string{
		"SFM_DATABASE_URL": pgtest.NewDatabase(t), "SFM_SECRET_KEY": testSecretKey, "SFM_DATA_DIR": t.TempDir(),
	}
	if code, _, errs := run(t, context.Background(), env, "admin", "user", "create", "--name", "X"); code != 2 || !strings.Contains(errs, "--email is required") {
		t.Errorf("without --email: code = %d, stderr = %q", code, errs)
	}
	if code, _, errs := run(t, context.Background(), env, "admin", "frobnicate"); code != 2 || !strings.Contains(errs, "Usage: sfm admin") {
		t.Errorf("unknown admin command: code = %d, stderr = %q", code, errs)
	}
	withStdin(t, "short\n")
	if code, _, errs := run(t, context.Background(), env, "admin", "user", "create", "--email", "a@example.com", "--name", "A"); code != 1 || !strings.Contains(errs, "sfm: invalid_password: ") {
		t.Errorf("short password: code = %d, stderr = %q", code, errs)
	}
	for i, want := range []int{0, 1} {
		withStdin(t, "12345678\n")
		code, _, errs := run(t, context.Background(), env, "admin", "user", "create", "--email", "b@example.com", "--name", "B")
		if code != want || (want == 1 && !strings.Contains(errs, "sfm: email_taken: ")) {
			t.Errorf("create #%d: code = %d, stderr = %q", i+1, code, errs)
		}
	}
	if code, out, _ := run(t, context.Background(), nil, "--help"); code != 0 || !strings.Contains(out, "admin user create") {
		t.Errorf("the usage text must list the admin command: %q", out)
	}
}
