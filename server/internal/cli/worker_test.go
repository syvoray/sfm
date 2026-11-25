// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package cli

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/testutil/exttool"
	"github.com/syvoray/sfm/server/internal/testutil/filestest"
	"github.com/syvoray/sfm/server/internal/testutil/samples"
	"github.com/syvoray/sfm/server/internal/thumbs"
	"github.com/syvoray/sfm/server/internal/toolrun"
)

func worldEnv(t *testing.T, w *filestest.World) map[string]string {
	return map[string]string{
		"SFM_DATABASE_URL": w.DSN, "SFM_SECRET_KEY": filestest.SecretKeyBase64, "SFM_DATA_DIR": w.DataDir,
		"SFM_HTTP_ADDR": freeAddr(t), "SFM_METRICS_ADDR": freeAddr(t), "SFM_LOG_LEVEL": "error",
	}
}

// startCommand runs "sfm <args>" until the test ends, once /healthz on healthAddr answers 200, and
// checks that it exits with 0 when cancelled.
func startCommand(t *testing.T, env map[string]string, healthAddr string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() { code, _, _ := run(t, ctx, env, args...); done <- code }()
	deadline := time.Now().Add(20 * time.Second)
	for {
		if code, _ := getJSON(t, "http://"+healthAddr+"/healthz"); code == 200 {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("sfm %v did not become healthy", args)
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Cleanup(func() {
		cancel()
		select {
		case code := <-done:
			if code != 0 {
				t.Errorf("sfm %v exited with %d", args, code)
			}
		case <-time.After(15 * time.Second):
			t.Errorf("sfm %v did not stop", args)
		}
	})
}

func scalar(t *testing.T, dsn, sql string, args ...any) int {
	t.Helper()
	c, err := pgx.Connect(context.Background(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close(context.Background()) }()
	var n int
	if err := c.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestAdminImportThroughABackgroundProcess(t *testing.T) {
	exttool.Require(t, "ffmpeg", "ffprobe")
	for _, c := range []struct {
		args   []string
		health string // the variable whose address serves /healthz
	}{{[]string{"worker"}, "SFM_METRICS_ADDR"}, {[]string{"serve", "--with-worker"}, "SFM_HTTP_ADDR"}} {
		t.Run(strings.Join(c.args, " "), func(t *testing.T) {
			w := filestest.New(t)
			env := worldEnv(t, w)
			startCommand(t, env, env[c.health], c.args...)
			src := t.TempDir()
			png := samples.PNG(64, 48)
			for name, body := range map[string][]byte{"pic.png": png, "notes.txt": []byte("hello"), ".DS_Store": []byte("x")} {
				if err := os.WriteFile(filepath.Join(src, name), body, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			code, out, errs := run(t, context.Background(), env, "admin", "import", src, "--user", w.Email, "--into", "/Imported")
			if code != 0 || !strings.Contains(out, "done: 2 imported, 0 skipped, 1 ignored, 0 failed") {
				t.Fatalf("code %d\nstdout %s\nstderr %s", code, out, errs)
			}
			if want := fmt.Sprintf("would import 2 files, %d bytes (document: 1, image: 1)\n", len(png)+len("hello")); !strings.HasPrefix(out, want) {
				t.Errorf("stdout must start with %q:\n%s", want, out)
			}
			// The probe stage, not the run: since P05 a run also waits for AI stages, which stay
			// no_model here (no AI is configured), so its status ends partial.
			deadline := time.Now().Add(30 * time.Second)
			for scalar(t, w.DSN, "SELECT count(*) FROM pipeline_runs WHERE stages->'probe'->>'state' = 'done'") != 2 {
				if time.Now().After(deadline) {
					t.Fatal("the probes of the imported files did not finish")
				}
				time.Sleep(100 * time.Millisecond)
			}
			sum := sha256.Sum256(png)
			if !thumbs.NewStore(filepath.Join(w.DataDir, "thumbs"), toolrun.Options{}).Has(hex.EncodeToString(sum[:])) {
				t.Error("no thumbnail for the imported picture")
			}
		})
	}
}

func TestServeWithoutWorkerLeavesJobsQueued(t *testing.T) {
	w := filestest.New(t)
	env := worldEnv(t, w)
	startCommand(t, env, env["SFM_HTTP_ADDR"], "serve")
	src := t.TempDir()
	if err := os.WriteFile(filepath.Join(src, "a.txt"), []byte("a"), 0o644); err != nil {
		t.Fatal(err)
	}
	if code, _, errs := run(t, context.Background(), env, "admin", "import", "--detach", "--user", w.Email, src); code != 0 {
		t.Fatalf("code %d: %s", code, errs)
	}
	time.Sleep(time.Second)
	if n := scalar(t, w.DSN, "SELECT count(*) FROM imports WHERE state = 'queued'"); n != 1 {
		t.Errorf("queued imports = %d; serve without --with-worker must not run jobs", n)
	}
}

func TestWorkerServesHealthAndMetricsOnTheMetricsAddress(t *testing.T) {
	w := filestest.New(t)
	env := worldEnv(t, w)
	startCommand(t, env, env["SFM_METRICS_ADDR"], "worker")
	if code, body := getJSON(t, "http://"+env["SFM_METRICS_ADDR"]+"/healthz"); code != 200 || body["status"] != "ok" {
		t.Errorf("/healthz = %d %v", code, body)
	}
	if conn, err := net.DialTimeout("tcp", env["SFM_HTTP_ADDR"], time.Second); err == nil {
		_ = conn.Close()
		t.Error("the worker must not listen on SFM_HTTP_ADDR")
	}
	if code, _, errs := run(t, context.Background(), env, "healthcheck", "--metrics"); code != 0 {
		t.Errorf("healthcheck --metrics = %d: %s", code, errs)
	}
	// Every periodic task runs once right after the worker starts.
	scheduled := func(out string) bool {
		for _, name := range []string{"jobs-cleanup", "purge-trash", "prune-versions", "uploads-cleanup", "thumbs-sweep", "pipeline-backfill"} {
			if !strings.Contains(out, `sfm_scheduled_runs_total{name="`+name+`",outcome="ok"} 1`) {
				return false
			}
		}
		return true
	}
	var out string
	deadline := time.Now().Add(15 * time.Second)
	for !scheduled(out) {
		if time.Now().After(deadline) {
			t.Fatalf("worker metrics:\n%s", out)
		}
		time.Sleep(100 * time.Millisecond)
		if resp, err := http.Get("http://" + env["SFM_METRICS_ADDR"] + "/metrics"); err == nil {
			b, _ := io.ReadAll(resp.Body)
			_ = resp.Body.Close()
			out = string(b)
		}
	}
	if !strings.Contains(out, "sfm_build_info") {
		t.Errorf("worker metrics lack sfm_build_info:\n%s", out)
	}
}

func TestHealthcheckMetricsNeedsTheAddress(t *testing.T) {
	code, _, errs := run(t, context.Background(), map[string]string{"SFM_METRICS_ADDR": ""}, "healthcheck", "--metrics")
	if code != 1 || !strings.Contains(errs, "sfm: SFM_METRICS_ADDR is not set") {
		t.Errorf("code %d, stderr %q", code, errs)
	}
	if code, _, _ := run(t, context.Background(), map[string]string{"SFM_METRICS_ADDR": freeAddr(t)}, "healthcheck", "--metrics"); code != 1 {
		t.Errorf("nothing listening: code %d, want 1", code)
	}
}
