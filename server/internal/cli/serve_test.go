// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package cli

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

func getJSON(t *testing.T, url string) (int, map[string]any) {
	t.Helper()
	resp, err := http.Get(url)
	if err != nil {
		return 0, nil
	}
	defer func() { _ = resp.Body.Close() }()
	var body map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&body)
	return resp.StatusCode, body
}

// startServe runs "sfm serve" in the background and waits until /readyz answers 200.
func startServe(t *testing.T, env map[string]string) (stop func() int) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() {
		code, _, _ := run(t, ctx, env, "serve")
		done <- code
	}()
	deadline := time.Now().Add(15 * time.Second)
	for {
		if code, _ := getJSON(t, "http://"+env["SFM_HTTP_ADDR"]+"/readyz"); code == 200 {
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatal("server did not become ready in 15s")
		}
		time.Sleep(50 * time.Millisecond)
	}
	return func() int {
		cancel()
		select {
		case code := <-done:
			return code
		case <-time.After(10 * time.Second):
			t.Fatal("serve did not stop within 10s of cancellation")
			return -1
		}
	}
}

func TestServeEndToEnd(t *testing.T) {
	env := map[string]string{
		"SFM_DATABASE_URL": pgtest.NewDatabase(t), "SFM_HTTP_ADDR": freeAddr(t),
		"SFM_SECRET_KEY": testSecretKey, "SFM_DATA_DIR": t.TempDir(),
	}

	stop := startServe(t, env)
	code, info := getJSON(t, "http://"+env["SFM_HTTP_ADDR"]+"/v1/server-info")
	if code != 200 || info["api_version"] != "v1" {
		t.Fatalf("server-info: %d %v", code, info)
	}
	first, _ := info["instance_id"].(string)
	if id, err := uuid.Parse(first); err != nil || id.Version() != 7 {
		t.Fatalf("instance_id %q is not a UUIDv7", first)
	}
	if features, _ := info["features"].([]any); !slices.Contains(features, any("ask")) {
		t.Errorf("features = %v, want ask among them", info["features"])
	}
	askResp, err := http.Post("http://"+env["SFM_HTTP_ADDR"]+"/v1/ask", "application/json", strings.NewReader(`{"question":"q"}`))
	if err != nil {
		t.Fatal(err)
	}
	var problem map[string]any
	_ = json.NewDecoder(askResp.Body).Decode(&problem)
	_ = askResp.Body.Close()
	if askResp.StatusCode != http.StatusUnauthorized || problem["code"] != "unauthenticated" {
		t.Errorf("POST /v1/ask without a token: %d %v, want a 401 problem", askResp.StatusCode, problem)
	}
	if code := stop(); code != 0 {
		t.Errorf("exit code after cancellation = %d, want 0", code)
	}

	// Auto-migration ran on first start; a restart on the same database keeps the identity.
	env["SFM_HTTP_ADDR"] = freeAddr(t)
	stop = startServe(t, env)
	_, info = getJSON(t, "http://"+env["SFM_HTTP_ADDR"]+"/v1/server-info")
	if info["instance_id"] != first {
		t.Errorf("instance_id changed across restarts: %v, want %s", info["instance_id"], first)
	}
	stop()
}

func TestServeLogsRedactedDatabaseURL(t *testing.T) {
	dsn := pgtest.NewDatabase(t)
	env := map[string]string{
		"SFM_DATABASE_URL": dsn, "SFM_HTTP_ADDR": freeAddr(t),
		"SFM_SECRET_KEY": testSecretKey, "SFM_DATA_DIR": t.TempDir(),
	}
	ctx, cancel := context.WithCancel(context.Background())
	var out, errb bytes.Buffer
	done := make(chan int, 1)
	go func() { done <- Run(ctx, []string{"serve"}, func(k string) string { return env[k] }, &out, &errb) }()
	for i := 0; i < 300; i++ {
		if code, _ := getJSON(t, "http://"+env["SFM_HTTP_ADDR"]+"/readyz"); code == 200 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	<-done
	if !strings.Contains(out.String(), "REDACTED") || strings.Contains(out.String(), ":sfm@") {
		t.Errorf("startup log must show the redacted URL and never the password:\n%s", out.String())
	}
}

func TestRunHTTPDrainsInFlightRequests(t *testing.T) {
	started := make(chan struct{})
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(started)
		time.Sleep(300 * time.Millisecond)
		_, _ = io.WriteString(w, "done")
	})}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	served := make(chan error, 1)
	go func() { served <- runHTTP(ctx, srv, ln, 5*time.Second) }()

	body := make(chan string, 1)
	go func() {
		resp, err := http.Get("http://" + ln.Addr().String() + "/")
		if err != nil {
			body <- "error: " + err.Error()
			return
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		body <- string(b)
	}()

	<-started
	cancel() // shutdown begins while the request is in flight
	if got := <-body; got != "done" {
		t.Errorf("in-flight request got %q, want it to complete with \"done\"", got)
	}
	if err := <-served; err != nil {
		t.Errorf("runHTTP = %v, want nil on a clean shutdown", err)
	}
}

func TestMetricsListenerIsSeparate(t *testing.T) {
	env := map[string]string{
		"SFM_DATABASE_URL": pgtest.NewDatabase(t),
		"SFM_HTTP_ADDR":    freeAddr(t),
		"SFM_METRICS_ADDR": freeAddr(t),
		"SFM_SECRET_KEY":   testSecretKey,
		"SFM_DATA_DIR":     t.TempDir(),
	}
	stop := startServe(t, env)
	defer stop()

	getJSON(t, "http://"+env["SFM_HTTP_ADDR"]+"/healthz")

	resp, err := http.Get("http://" + env["SFM_METRICS_ADDR"] + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	b, _ := io.ReadAll(resp.Body)
	out := string(b)
	if resp.StatusCode != 200 || !strings.Contains(out, "sfm_build_info") ||
		!strings.Contains(out, `sfm_http_requests_total{method="GET",route="/healthz",status="200"}`) {
		t.Errorf("metrics listener: %d\n%s", resp.StatusCode, out)
	}

	if code, body := getJSON(t, "http://"+env["SFM_HTTP_ADDR"]+"/metrics"); code != 404 || body["code"] != "not_found" {
		t.Errorf("/metrics on the API listener: %d %v, want a 404 problem", code, body)
	}
}

// serveEnv is the environment of a serve process on a fresh database.
func serveEnv(t *testing.T) map[string]string {
	return map[string]string{
		"SFM_DATABASE_URL": pgtest.NewDatabase(t), "SFM_HTTP_ADDR": freeAddr(t),
		"SFM_SECRET_KEY": testSecretKey, "SFM_DATA_DIR": t.TempDir(),
	}
}

// postJSON sends body to url with an optional bearer token and decodes the JSON answer.
func postJSON(t *testing.T, url, token, body string) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest("POST", url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestServeSetsUpTheFirstAdmin(t *testing.T) {
	env := serveEnv(t)
	stop := startServe(t, env)
	defer stop()
	base := "http://" + env["SFM_HTTP_ADDR"]

	code, s := postJSON(t, base+"/v1/setup", "",
		`{"email":"admin@example.com","name":"Admin","password":"correct horse battery staple","device_name":"cli test","platform":"cli"}`)
	token, _ := s["access_token"].(string)
	if code != 201 || token == "" {
		t.Fatalf("setup = %d %v", code, s)
	}
	req, _ := http.NewRequest("GET", base+"/v1/me", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != 200 {
		t.Errorf("/v1/me with the new token = %d", resp.StatusCode)
	}
}

func TestServeAdvertisesFilesAndTheUploadLimit(t *testing.T) {
	env := serveEnv(t)
	env["SFM_MAX_UPLOAD_BYTES"] = "1048576"
	env["SFM_NOTE_MAX_DURATION"] = "90s"
	stop := startServe(t, env)
	defer stop()
	_, info := getJSON(t, "http://"+env["SFM_HTTP_ADDR"]+"/v1/server-info")
	features, _ := info["features"].([]any)
	limits, _ := info["limits"].(map[string]any)
	if !slices.Contains(features, any("files")) || limits["max_upload_bytes"] != float64(1048576) {
		t.Errorf("server-info = %v", info)
	}
	if !slices.Contains(features, any("search")) {
		t.Errorf("features = %v, want search", features)
	}
	if !slices.Contains(features, any("ingestion")) || limits["note_max_duration_ms"] != float64(90000) {
		t.Errorf("server-info = %v, want the ingestion feature and note_max_duration_ms 90000", info)
	}
}

// Apps keep an event stream open all the time: stopping the server must end those streams and
// exit cleanly, not wait out the shutdown timeout and exit 1.
func TestServeStopsPromptlyWithAnEventStreamOpen(t *testing.T) {
	env := serveEnv(t)
	env["SFM_SHUTDOWN_TIMEOUT"] = "8s"
	stop := startServe(t, env)
	base := "http://" + env["SFM_HTTP_ADDR"]
	code, s := postJSON(t, base+"/v1/setup", "",
		`{"email":"admin@example.com","name":"Admin","password":"correct horse battery staple","device_name":"t","platform":"cli"}`)
	token, _ := s["access_token"].(string)
	if code != 201 || token == "" {
		t.Fatalf("setup = %d %v", code, s)
	}
	req, _ := http.NewRequest("GET", base+"/v1/events", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	if line, err := bufio.NewReader(resp.Body).ReadString('\n'); err != nil || line != ": connected\n" {
		t.Fatalf("first line of the stream = %q, %v", line, err)
	}
	start := time.Now()
	if code := stop(); code != 0 || time.Since(start) > 5*time.Second {
		t.Errorf("stop with a stream open = exit %d after %v; want 0, well within the 8 s shutdown timeout", code, time.Since(start))
	}
}
