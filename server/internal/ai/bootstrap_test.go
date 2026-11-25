// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/catalog"
)

const fakeBootstrap = `version: 1
connections:
  - name: fakeai
    preset: openai-compatible
    base_url: ${FAKE_URL}
    api_key: ${FAKE_KEY}
    extra_headers: { X-Tenant: "${FAKE_TENANT}" }
    max_concurrency: 8
    models:
      - { name: fake-chat, roles: [chat] }
      - { name: fake-vision, roles: [vision] }
      - { name: fake-asr, roles: [asr] }
      - { name: fake-embed, roles: [embed] }
      - { name: fake-rerank, roles: [rerank], adapters: { rerank: rerank-http } }
roles:
  chat: { connection: fakeai, model: fake-chat, uses: { ask: { reasoning: medium } } }
  vision: { connection: fakeai, model: fake-vision }
  asr: { connection: fakeai, model: fake-asr }
  embed: { connection: fakeai, model: fake-embed }
  rerank: { connection: fakeai, model: fake-rerank, concurrency: 4 }
settings:
  query_understanding: "off"
`

func (e *env) getenv(name string) string {
	return map[string]string{"FAKE_URL": e.fake.URL(), "FAKE_KEY": "sk-bootstrap-secret", "FAKE_TENANT": "acme"}[name]
}

func writeFile(t *testing.T, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "ai-bootstrap.yaml")
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBootstrapAppliesOnceOnAnEmptyConfiguration(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	path := writeFile(t, fakeBootstrap)
	applied, err := e.svc.Bootstrap(ctx, path, e.getenv)
	if err != nil || !applied {
		t.Fatalf("applied = %v, %v", applied, err)
	}
	conns := e.svc.Connections()
	if len(conns) != 1 || !conns[0].HasCredential || !slices.Equal(conns[0].ExtraHeaderNames, []string{"X-Tenant"}) || conns[0].MaxConcurrency != 8 {
		t.Errorf("connections = %+v", conns)
	}
	if n := len(e.svc.Models(nil)); n != 5 {
		t.Errorf("models = %d", n)
	}
	for _, b := range e.svc.Bindings() {
		if b.ModelID == nil || b.Status.Reason != ai.ReasonProbePending {
			t.Errorf("%s = %+v", b.Role, b.Status)
		}
	}
	if b := e.svc.Bindings()[0]; b.Uses[ai.UseAsk].Reasoning != "medium" {
		t.Errorf("chat uses = %+v", b.Uses)
	}
	if b := e.svc.Bindings()[4]; b.Concurrency != 4 {
		t.Errorf("rerank concurrency = %d", b.Concurrency)
	}
	if s := e.svc.Settings(); s.QueryUnderstanding != "off" {
		t.Errorf("settings = %+v", s)
	}
	tick(t, e.svc)
	for _, s := range e.svc.Statuses() {
		if !s.Available {
			t.Errorf("after the health check %s = %+v", s.Role, s)
		}
	}
	again, err := e.start(e.cfg).Bootstrap(ctx, path, e.getenv)
	if err != nil || again {
		t.Errorf("second start: %v, %v", again, err)
	}
}

func TestBootstrapSkipsAConfiguredServerWithoutReadingTheFile(t *testing.T) {
	e := newEnv(t)
	e.fakeConn("Made by hand")
	applied, err := e.svc.Bootstrap(context.Background(), filepath.Join(t.TempDir(), "missing.yaml"), e.getenv)
	if err != nil || applied {
		t.Errorf("applied = %v, %v", applied, err)
	}
	if applied, err := e.svc.Bootstrap(context.Background(), "", e.getenv); err != nil || applied {
		t.Errorf("no file: %v, %v", applied, err)
	}
}

func TestBootstrapRejectsBadFilesBeforeWriting(t *testing.T) {
	e := newEnv(t)
	e.res.Set("api.example.test", "203.0.113.5")
	external := `version: 1
connections:
  - name: cloud
    preset: openai
    base_url: https://api.example.test/v1
    api_key: sk-should-not-leak
    models: [{ name: gpt, roles: [chat] }]
`
	cases := map[string]struct{ file, want string }{
		"unknown field":        {strings.Replace(fakeBootstrap, "base_url:", "base_ulr:", 1), "base_ulr"},
		"version":              {strings.Replace(fakeBootstrap, "version: 1", "version: 2", 1), "version"},
		"unknown preset":       {strings.Replace(fakeBootstrap, "openai-compatible", "acme", 1), "acme"},
		"missing variable":     {strings.Replace(fakeBootstrap, "${FAKE_KEY}", "${NOT_SET}", 1), "NOT_SET"},
		"role the model lacks": {strings.Replace(fakeBootstrap, "model: fake-vision", "model: fake-chat", 1), "roles.vision"},
		"unknown model":        {strings.Replace(fakeBootstrap, "model: fake-asr", "model: whisper", 1), "roles.asr"},
		"bad adapter":          {strings.Replace(fakeBootstrap, "rerank: rerank-http", "rerank: anthropic", 1), "adapters"},
		"bad setting":          {strings.Replace(fakeBootstrap, `"off"`, "never", 1), "query_understanding"},
		"external unconfirmed": {external, "confirm_external"},
		"external, no budgets": {strings.Replace(external, "    api_key:", "    confirm_external: true\n    api_key:", 1), "budget"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := e.svc.Bootstrap(context.Background(), writeFile(t, tc.file), e.getenv)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want one mentioning %q", err, tc.want)
			}
			if err != nil && strings.Contains(err.Error(), "sk-should-not-leak") {
				t.Errorf("the error repeats a key: %v", err)
			}
		})
	}
	if n := len(e.svc.Connections()); n != 0 {
		t.Fatalf("a rejected file wrote %d connections", n)
	}
	if applied, err := e.svc.Bootstrap(context.Background(), writeFile(t, fakeBootstrap), e.getenv); err != nil || !applied {
		t.Errorf("a good file after bad ones: %v, %v", applied, err)
	}
}

// Every documented example, and the file of the development stack, must parse with the catalog.
func TestBootstrapExamplesAreValid(t *testing.T) {
	files, _ := filepath.Glob("../../../docs/ai/examples/*.yaml")
	files = append(files, "../../../infra/compose/ai-bootstrap.dev.yaml")
	if len(files) != 5 {
		t.Fatalf("found %v", files)
	}
	anyValue := func(name string) string {
		if strings.HasSuffix(name, "_HOST") {
			return "gpu.example.lan"
		}
		return "value-of-" + strings.ToLower(name)
	}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ai.ParseBootstrap(b, anyValue, catalog.Default()); err != nil {
			t.Errorf("%s: %v", filepath.Base(f), err)
		}
	}
}

// --- beyond the plan's tests ------------------------------------------------------------------------

func TestBootstrapErrorsNeverQuoteAValue(t *testing.T) {
	for name, file := range map[string]string{
		"a key in a number": strings.Replace(fakeBootstrap, "max_concurrency: 8", "max_concurrency: sk-should-not-leak", 1),
		"two documents":     fakeBootstrap + "---\nversion: 1\napi: sk-should-not-leak\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ai.ParseBootstrap([]byte(file), func(string) string { return "x" }, catalog.Default())
			if err == nil || strings.Contains(err.Error(), "sk-") {
				t.Errorf("err = %v", err)
			}
		})
	}
}

func TestBootstrapRefusesExternalConnectionsUnderDeny(t *testing.T) {
	e := newEnv(t, func(c *ai.Config) { c.External = "deny" })
	e.res.Set("api.example.test", "203.0.113.5")
	file := `version: 1
connections:
  - name: cloud
    preset: openai
    base_url: https://api.example.test/v1
    confirm_external: true
    budgets: { chat: { mode: unlimited }, vision: { mode: unlimited }, asr: { mode: unlimited }, embed: { mode: unlimited }, rerank: { mode: unlimited } }
    models: [{ name: gpt, roles: [chat] }]
`
	_, err := e.svc.Bootstrap(context.Background(), writeFile(t, file), e.getenv)
	if err == nil || !strings.Contains(err.Error(), "connections[0].base_url") || !strings.Contains(err.Error(), "deny") {
		t.Errorf("err = %v", err)
	}
	if n := len(e.svc.Connections()); n != 0 {
		t.Errorf("%d connections written", n)
	}
}

func TestBootstrapStopsOnAHostThatDoesNotResolve(t *testing.T) {
	e := newEnv(t)
	file := strings.Replace(fakeBootstrap, "${FAKE_URL}", "http://${AI_HOST}:8000/v1", 1)
	getenv := func(name string) string {
		if name == "AI_HOST" {
			return "nowhere.lan"
		}
		return e.getenv(name)
	}
	_, err := e.svc.Bootstrap(context.Background(), writeFile(t, file), getenv)
	if err == nil || !strings.Contains(err.Error(), "connections[0].base_url") || strings.Contains(err.Error(), "nowhere") {
		t.Errorf("err = %v", err)
	}
}

// Once applied, a file is never applied again, even after every connection is gone.
func TestBootstrapAppliesOnlyOnce(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	path := writeFile(t, fakeBootstrap)
	if applied, err := e.svc.Bootstrap(ctx, path, e.getenv); err != nil || !applied {
		t.Fatalf("applied = %v, %v", applied, err)
	}
	for _, r := range ai.Roles {
		if err := e.svc.Unbind(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.svc.DeleteConnection(ctx, e.svc.Connections()[0].ID); err != nil {
		t.Fatal(err)
	}
	// The file is not even read: a path that does not exist answers as well.
	if applied, err := e.svc.Bootstrap(ctx, filepath.Join(t.TempDir(), "missing.yaml"), e.getenv); err != nil || applied {
		t.Errorf("after the connections were removed: %v, %v", applied, err)
	}
	if applied, err := e.svc.Bootstrap(ctx, path, e.getenv); err != nil || applied || len(e.svc.Connections()) != 0 {
		t.Errorf("the same file again: %v, %v, %d connections", applied, err, len(e.svc.Connections()))
	}
}

// ${NAME} is replaced in base_url, api_key and the header values only.
func TestBootstrapReplacesVariablesOnlyWhereDocumented(t *testing.T) {
	e := newEnv(t)
	file := strings.Replace(fakeBootstrap, "name: fakeai", `name: "${FAKE_TENANT}"`, 1)
	for _, r := range []string{"chat", "vision", "asr", "embed", "rerank"} {
		file = strings.Replace(file, r+": { connection: fakeai", r+`: { connection: "${FAKE_TENANT}"`, 1)
	}
	if applied, err := e.svc.Bootstrap(context.Background(), writeFile(t, file), e.getenv); err != nil || !applied {
		t.Fatalf("applied = %v, %v", applied, err)
	}
	if c := e.svc.Connections()[0]; c.Name != "${FAKE_TENANT}" || c.BaseURL != e.fake.URL() {
		t.Errorf("connection = %+v", c)
	}
}

func TestBootstrapChecksProfilesAndOptionsStrictly(t *testing.T) {
	for name, tc := range map[string]struct{ file, want string }{
		"profile field": {strings.Replace(fakeBootstrap, "roles: [embed] }", "roles: [embed], manual_profile: { embed: { dimensions: 8 } } }", 1), "connections[0].models[3].manual_profile"},
		"profile rule":  {strings.Replace(fakeBootstrap, "roles: [embed] }", "roles: [embed], manual_profile: { embed: { output_dimension: 0 } } }", 1), "connections[0].models[3].manual_profile"},
		"option":        {strings.Replace(fakeBootstrap, "max_concurrency: 8", "max_concurrency: 8\n    options: { chat: { structured_output: xml } }", 1), "connections[0].options"},
		"budget mode":   {strings.Replace(fakeBootstrap, "max_concurrency: 8", "max_concurrency: 8\n    budgets: { chat: { mode: daily } }", 1), "connections[0].budgets"},
		"uses field":    {strings.Replace(fakeBootstrap, "reasoning: medium", "effort: medium", 1), "roles.chat.uses"},
		"concurrency":   {strings.Replace(fakeBootstrap, "concurrency: 4", "concurrency: 65", 1), "roles.rerank.concurrency"},
		"duplicate":     {strings.Replace(fakeBootstrap, "fake-vision, roles", "fake-chat, roles", 1), "connections[0].models[1].name"},
		"unknown role":  {strings.Replace(fakeBootstrap, "  asr: { connection", "  tts: { connection", 1), "roles.tts: not a role"},
		"no version":    {strings.Replace(fakeBootstrap, "version: 1\n", "", 1), "version"},
		"same name":     {strings.Replace(fakeBootstrap, "roles:\n", "  - { name: FakeAI, preset: openai-compatible, base_url: http://127.0.0.1:2/v1 }\nroles:\n", 1), "connections[1].name"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := ai.ParseBootstrap([]byte(tc.file), func(n string) string { return "http://127.0.0.1:1/v1" }, catalog.Default())
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want one at %s", err, tc.want)
			}
		})
	}
}

// Each model gets its discovered profile after the commit, as CreateModel gives it.
func TestBootstrapReadsTheDiscoveredProfiles(t *testing.T) {
	e := newEnv(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"m1","max_model_len":32768}]}`)
	}))
	defer srv.Close()
	file := "version: 1\nconnections:\n  - name: vLLM\n    preset: vllm\n    base_url: " + srv.URL + "/v1\n    models: [{ name: m1, roles: [chat] }]\n"
	if applied, err := e.svc.Bootstrap(context.Background(), writeFile(t, file), e.getenv); err != nil || !applied {
		t.Fatalf("applied = %v, %v", applied, err)
	}
	m := e.svc.Models(nil)[0]
	if m.Sources["chat.context_tokens"] != catalog.SourceDiscovery || m.Profile.Chat == nil || *m.Profile.Chat.ContextTokens != 32768 {
		t.Errorf("model = %+v", m)
	}
}

// --- final review fixes -----------------------------------------------------------------------------

// The discovery after the commit asks every connection at once: a start with several slow providers
// waits for the slowest one, not for their sum.
func TestBootstrapDiscoversTheConnectionsAtOnce(t *testing.T) {
	e := newEnv(t)
	slow := func() *httptest.Server {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(600 * time.Millisecond)
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"m1","max_model_len":4096}]}`)
		}))
		t.Cleanup(srv.Close)
		return srv
	}
	a, b := slow(), slow()
	file := "version: 1\nconnections:\n" +
		"  - { name: A, preset: vllm, base_url: " + a.URL + "/v1, models: [{ name: m1, roles: [chat] }] }\n" +
		"  - { name: B, preset: vllm, base_url: " + b.URL + "/v1, models: [{ name: m1, roles: [embed] }] }\n"
	start := time.Now()
	if applied, err := e.svc.Bootstrap(context.Background(), writeFile(t, file), e.getenv); err != nil || !applied {
		t.Fatalf("applied = %v, %v", applied, err)
	}
	if took := time.Since(start); took > 1100*time.Millisecond {
		t.Errorf("the bootstrap took %v: the connections were asked one after the other", took)
	}
	for _, m := range e.svc.Models(nil) {
		if m.Sources["chat.context_tokens"] != catalog.SourceDiscovery {
			t.Errorf("model %s of connection %s has no discovered profile: %v", m.Name, m.ConnectionID, m.Sources)
		}
	}
}
