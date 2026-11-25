// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package cli

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

// testSecretKey is the standard base64 of the bytes 0x00 to 0x1f.
const testSecretKey = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="

func run(t *testing.T, ctx context.Context, env map[string]string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	var out, errb bytes.Buffer
	code = Run(ctx, args, func(k string) string { return env[k] }, &out, &errb)
	return code, out.String(), errb.String()
}

// freeAddr returns a loopback address whose port was free a moment ago.
func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	return ln.Addr().String()
}

func TestVersion(t *testing.T) {
	code, out, _ := run(t, context.Background(), nil, "version")
	if code != 0 || out != "sfm dev (unknown)\n" {
		t.Errorf("code = %d, stdout = %q", code, out)
	}
}

func TestNoCommandAndUnknownCommandExit2(t *testing.T) {
	for _, args := range [][]string{nil, {"frobnicate"}} {
		code, out, errs := run(t, context.Background(), nil, args...)
		if code != 2 || out != "" || !strings.Contains(errs, "Usage: sfm <command>") {
			t.Errorf("args %v: code = %d, stdout = %q, stderr = %q", args, code, out, errs)
		}
	}
	if _, _, errs := run(t, context.Background(), nil, "frobnicate"); !strings.Contains(errs, `unknown command "frobnicate"`) {
		t.Errorf("stderr = %q", errs)
	}
}

func TestHelpExits0OnStdout(t *testing.T) {
	code, out, errs := run(t, context.Background(), nil, "--help")
	if code != 0 || !strings.HasPrefix(out, "Usage: sfm <command>") || errs != "" {
		t.Errorf("code = %d, stdout = %q, stderr = %q", code, out, errs)
	}
}

func TestServeWithoutDatabaseURLExits2(t *testing.T) {
	code, _, errs := run(t, context.Background(), map[string]string{}, "serve")
	if code != 2 || !strings.Contains(errs, "sfm: invalid configuration: SFM_DATABASE_URL: ") {
		t.Errorf("code = %d, stderr = %q", code, errs)
	}
}

func TestServeUnreachableDatabaseExits1(t *testing.T) {
	start := time.Now()
	code, out, errs := run(t, context.Background(), map[string]string{
		"SFM_DATABASE_URL":       "postgres://sfm:hunter2@127.0.0.1:1/sfm?sslmode=disable",
		"SFM_DB_CONNECT_TIMEOUT": "2s",
		"SFM_HTTP_ADDR":          freeAddr(t),
		"SFM_SECRET_KEY":         testSecretKey,
		"SFM_DATA_DIR":           t.TempDir(),
	}, "serve")
	if code != 1 {
		t.Errorf("code = %d, want 1", code)
	}
	if time.Since(start) > 10*time.Second {
		t.Errorf("took %v to give up", time.Since(start))
	}
	if strings.Contains(out+errs, "hunter2") {
		t.Errorf("output leaks the password:\n%s\n%s", out, errs)
	}
}

func TestMigrateUpAndStatus(t *testing.T) {
	env := map[string]string{
		"SFM_DATABASE_URL": pgtest.NewDatabase(t), "SFM_SECRET_KEY": testSecretKey, "SFM_DATA_DIR": t.TempDir(),
	}
	if _, out, _ := run(t, context.Background(), env, "migrate", "status"); !strings.Contains(out, "1\t00001_settings.sql\tpending\n") {
		t.Errorf("status before up = %q", out)
	}
	if code, out, errs := run(t, context.Background(), env, "migrate", "up"); code != 0 || !strings.HasPrefix(out, "applied ") {
		t.Errorf("up: code = %d, stdout = %q, stderr = %q", code, out, errs)
	}
	if _, out, _ := run(t, context.Background(), env, "migrate", "status"); !strings.Contains(out, "1\t00001_settings.sql\tapplied\n") {
		t.Errorf("status after up = %q", out)
	}
}

func TestHealthcheck(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	addr := strings.TrimPrefix(srv.URL, "http://")

	// No SFM_DATABASE_URL on purpose: the health check must not need it.
	if code, _, errs := run(t, context.Background(), map[string]string{"SFM_HTTP_ADDR": addr}, "healthcheck"); code != 0 {
		t.Errorf("healthy server: code = %d, stderr = %q", code, errs)
	}
	if code, _, _ := run(t, context.Background(), map[string]string{"SFM_HTTP_ADDR": freeAddr(t)}, "healthcheck"); code != 1 {
		t.Errorf("nothing listening: code = %d, want 1", code)
	}
}
