// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package cli

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/fakeai"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

const cliBootstrap = `version: 1
connections:
  - name: fake
    preset: openai-compatible
    base_url: ${FAKE_URL}
    models: [{ name: fake-chat, roles: [chat] }]
roles:
  chat: { connection: fake, model: fake-chat }
`

func TestServeWiresTheAILayer(t *testing.T) {
	fake := fakeai.New()
	defer fake.Close()
	dsn := pgtest.NewDatabase(t)
	addr := freeAddr(t)
	file := filepath.Join(t.TempDir(), "ai.yaml")
	if err := os.WriteFile(file, []byte(cliBootstrap), 0o600); err != nil {
		t.Fatal(err)
	}
	// The variables serve needs since P02 (the same as serveEnv in serve_test.go), plus the AI ones.
	env := map[string]string{
		"SFM_DATABASE_URL": dsn, "SFM_HTTP_ADDR": addr, "SFM_DATA_DIR": t.TempDir(),
		"SFM_SECRET_KEY":        base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)),
		"SFM_AI_BOOTSTRAP_FILE": file, "SFM_AI_HEALTH_INTERVAL": "1s", "FAKE_URL": fake.URL(),
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		code, _, _ := run(t, ctx, env, "serve")
		done <- code
	}()
	var info struct {
		Features []string `json:"features"`
	}
	deadline := time.Now().Add(15 * time.Second)
	for {
		resp, err := http.Get("http://" + addr + "/v1/server-info")
		if err == nil {
			_ = json.NewDecoder(resp.Body).Decode(&info)
			_ = resp.Body.Close()
			if resp.StatusCode == 200 {
				break
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("serve did not answer: %v", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
	if !slices.Contains(info.Features, "ai") || !slices.Contains(info.Features, "files") {
		t.Errorf("features = %v", info.Features)
	}
	st, err := store.Open(context.Background(), dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if n, err := st.Queries().CountAIConnections(context.Background()); err != nil || n != 1 {
		t.Errorf("connections after the bootstrap = %d, %v", n, err)
	}
	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Errorf("exit code %d", code)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("serve did not stop")
	}
}

// --- beyond the plan's tests ------------------------------------------------------------------------

// The worker applies the file too, runs the health checker, which tests the bound role, and serves
// the AI metrics on its metrics address.
func TestWorkerBootstrapsAndChecksTheAILayer(t *testing.T) {
	fake := fakeai.New()
	defer fake.Close()
	dsn := pgtest.NewDatabase(t)
	file := filepath.Join(t.TempDir(), "ai.yaml")
	if err := os.WriteFile(file, []byte(cliBootstrap), 0o600); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{
		"SFM_DATABASE_URL": dsn, "SFM_METRICS_ADDR": freeAddr(t), "SFM_DATA_DIR": t.TempDir(), "SFM_SECRET_KEY": testSecretKey,
		"SFM_LOG_LEVEL": "error", "SFM_AI_BOOTSTRAP_FILE": file, "SFM_AI_HEALTH_INTERVAL": "1s", "FAKE_URL": fake.URL(),
	}
	startCommand(t, env, env["SFM_METRICS_ADDR"], "worker")
	deadline := time.Now().Add(20 * time.Second)
	for scalar(t, dsn, `SELECT count(*) FROM ai_probes WHERE role = 'chat' AND outcome = 'passed'`) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the health checker never tested the bound chat role")
		}
		time.Sleep(100 * time.Millisecond)
	}
	resp, err := http.Get("http://" + env["SFM_METRICS_ADDR"] + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var body bytes.Buffer
	_, _ = body.ReadFrom(resp.Body)
	if !strings.Contains(body.String(), "sfm_ai_role_available{") {
		t.Errorf("the worker's metrics have no AI role availability")
	}
}

// A file that cannot be applied is logged and the server still starts.
func TestServeStartsWhenTheBootstrapFileFails(t *testing.T) {
	env := serveEnv(t)
	file := filepath.Join(t.TempDir(), "ai.yaml")
	if err := os.WriteFile(file, []byte("version: 2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	env["SFM_AI_BOOTSTRAP_FILE"] = file
	stop := startServe(t, env)
	defer stop()
	if code, _ := getJSON(t, "http://"+env["SFM_HTTP_ADDR"]+"/v1/server-info"); code != 200 {
		t.Errorf("server-info = %d", code)
	}
}

// What the worker's health checker finds reaches serve through the service's reload (ai.Run).
func TestServeSeesWhatTheWorkersHealthCheckFound(t *testing.T) {
	fake := fakeai.New()
	defer fake.Close()
	file := filepath.Join(t.TempDir(), "ai.yaml")
	if err := os.WriteFile(file, []byte(cliBootstrap), 0o600); err != nil {
		t.Fatal(err)
	}
	env := serveEnv(t)
	env["SFM_LOG_LEVEL"] = "error"
	env["SFM_AI_BOOTSTRAP_FILE"], env["SFM_AI_HEALTH_INTERVAL"], env["FAKE_URL"] = file, "1s", fake.URL()
	stop := startServe(t, env)
	defer stop()
	base := "http://" + env["SFM_HTTP_ADDR"]
	code, s := postJSON(t, base+"/v1/setup", "",
		`{"email":"admin@example.com","name":"Admin","password":"correct horse battery staple","device_name":"t","platform":"cli"}`)
	token, _ := s["access_token"].(string)
	if code != 201 || token == "" {
		t.Fatalf("setup = %d %v", code, s)
	}
	worker := maps.Clone(env)
	worker["SFM_HTTP_ADDR"], worker["SFM_METRICS_ADDR"] = freeAddr(t), freeAddr(t)
	startCommand(t, worker, worker["SFM_METRICS_ADDR"], "worker")
	deadline := time.Now().Add(20 * time.Second)
	for {
		req, _ := http.NewRequest("GET", base+"/v1/ai/status", nil)
		req.Header.Set("Authorization", "Bearer "+token)
		var st struct {
			Roles []struct {
				Role      string `json:"role"`
				Available bool   `json:"available"`
			} `json:"roles"`
		}
		if resp, err := http.DefaultClient.Do(req); err == nil {
			_ = json.NewDecoder(resp.Body).Decode(&st)
			_ = resp.Body.Close()
		}
		if len(st.Roles) > 0 && st.Roles[0].Role == "chat" && st.Roles[0].Available {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("serve never saw the chat role become available: %+v", st)
		}
		time.Sleep(100 * time.Millisecond)
	}
}
