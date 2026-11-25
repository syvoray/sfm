// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/ai/netguard"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/fakeai"
	"github.com/syvoray/sfm/server/internal/secrets"
)

func TestCreateConnectionSealsTheKeyAndNeverReturnsIt(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var mu sync.Mutex
	var seen http.Header
	rec := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = r.Header.Clone()
		mu.Unlock()
		_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"m1","object":"model"}]}`)
	}))
	defer rec.Close()
	c, err := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Gateway"), Preset: "openai-compatible", BaseURL: ptr(rec.URL + "/"),
		APIKey: ptr("sk-test-123"), ExtraHeaders: &map[string]string{"x-tenant": "acme"}})
	if err != nil {
		t.Fatal(err)
	}
	if !c.HasCredential || !slices.Equal(c.ExtraHeaderNames, []string{"X-Tenant"}) || c.BaseURL != rec.URL || c.Locality != netguard.Local {
		t.Errorf("connection = %+v", c)
	}
	if b, _ := json.Marshal(c); bytes.Contains(b, []byte("sk-test-123")) || bytes.Contains(b, []byte("acme")) {
		t.Errorf("a secret leaked into %s", b)
	}
	var cred, headers []byte
	if err := e.st.Pool().QueryRow(ctx, "SELECT credential, extra_headers FROM ai_connections WHERE id = $1", c.ID).Scan(&cred, &headers); err != nil {
		t.Fatal(err)
	}
	if len(cred) == 0 || bytes.Contains(cred, []byte("sk-test-123")) || bytes.Contains(headers, []byte("acme")) {
		t.Error("secrets must be sealed at rest")
	}
	if _, err := e.svc.DiscoverModels(ctx, c.ID); err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	if seen.Get("Authorization") != "Bearer sk-test-123" || seen.Get("X-Tenant") != "acme" {
		t.Errorf("headers sent = %v", seen)
	}
	mu.Unlock()
	if c, err = e.svc.UpdateConnection(ctx, c.ID, ai.ConnectionInput{APIKey: ptr("")}); err != nil || c.HasCredential {
		t.Fatalf("remove the key: %+v, %v", c, err)
	}
	_, _ = e.svc.DiscoverModels(ctx, c.ID)
	mu.Lock()
	defer mu.Unlock()
	if seen.Get("Authorization") != "" {
		t.Errorf("a removed key is still sent: %q", seen.Get("Authorization"))
	}
}

func TestCreateConnectionValidates(t *testing.T) {
	e := newEnv(t)
	e.fakeConn("Taken")
	base := func(mod func(*ai.ConnectionInput)) ai.ConnectionInput {
		in := ai.ConnectionInput{Name: ptr("New"), Preset: "openai-compatible", BaseURL: ptr(e.fake.URL())}
		mod(&in)
		return in
	}
	cases := []struct {
		name string
		in   ai.ConnectionInput
		kind apperr.Kind
		code string
	}{
		{"unknown preset", base(func(in *ai.ConnectionInput) { in.Preset = "acme" }), apperr.Invalid, "unknown_preset"},
		{"blank name", base(func(in *ai.ConnectionInput) { in.Name = ptr(" ") }), apperr.Invalid, "invalid_name"},
		{"no URL for a generic preset", base(func(in *ai.ConnectionInput) { in.BaseURL = nil }), apperr.Invalid, "invalid_base_url"},
		{"not http", base(func(in *ai.ConnectionInput) { in.BaseURL = ptr("ftp://10.0.0.1/v1") }), apperr.Invalid, "invalid_base_url"},
		{"user info", base(func(in *ai.ConnectionInput) { in.BaseURL = ptr("http://u:p@10.0.0.1/v1") }), apperr.Invalid, "invalid_base_url"},
		{"query string", base(func(in *ai.ConnectionInput) { in.BaseURL = ptr("http://10.0.0.1/v1?x=1") }), apperr.Invalid, "invalid_base_url"},
		{"unresolvable", base(func(in *ai.ConnectionInput) { in.BaseURL = ptr("http://nowhere.test/v1") }), apperr.Invalid, "unresolvable_host"},
		{"duplicate name", base(func(in *ai.ConnectionInput) { in.Name = ptr("TAKEN") }), apperr.Conflict, "name_conflict"},
		{"reserved header", base(func(in *ai.ConnectionInput) { in.ExtraHeaders = &map[string]string{"Host": "x"} }), apperr.Invalid, "invalid_header"},
		{"bad header name", base(func(in *ai.ConnectionInput) { in.ExtraHeaders = &map[string]string{"X Tenant": "x"} }), apperr.Invalid, "invalid_header"},
		{"header value with a newline", base(func(in *ai.ConnectionInput) { in.ExtraHeaders = &map[string]string{"X-A": "a\r\nb"} }), apperr.Invalid, "invalid_header"},
		{"unknown option", base(func(in *ai.ConnectionInput) { in.Options = json.RawMessage(`{"rerank":{"pth":"/x"}}`) }), apperr.Invalid, "invalid_options"},
		{"bad budget", base(func(in *ai.ConnectionInput) { in.Budgets = ai.Budgets{ai.RoleChat: {Mode: "monthly"}} }), apperr.Invalid, "invalid_budget"},
		{"no concurrency", base(func(in *ai.ConnectionInput) { in.MaxConcurrency = ptr(0) }), apperr.Invalid, "invalid_limits"},
		{"negative rate", base(func(in *ai.ConnectionInput) { in.RequestsPerMinute = ptr(-1) }), apperr.Invalid, "invalid_limits"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := e.svc.CreateConnection(context.Background(), tc.in)
			wantAppErr(t, err, tc.kind, tc.code)
		})
	}
	if n := len(e.svc.Connections()); n != 1 {
		t.Errorf("connections = %d, want only the first one", n)
	}
}

func TestExternalConnectionNeedsConfirmationWithBudgets(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.res.Set("api.example.test", "203.0.113.5")
	c, err := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Cloud"), Preset: "openai", BaseURL: ptr("https://api.example.test/v1"), APIKey: ptr("sk")})
	if err != nil || c.Locality != netguard.External || c.ExternalConfirmed {
		t.Fatalf("unconfirmed: %+v, %v", c, err)
	}
	_, err = e.svc.UpdateConnection(ctx, c.ID, ai.ConnectionInput{ConfirmExternal: true, Budgets: ai.Budgets{ai.RoleChat: {Mode: ai.BudgetUnits, Limit: 1e6}}})
	wantAppErr(t, err, apperr.Invalid, "budget_required")
	budgets := allBudgets(ai.BudgetUnlimited)
	budgets[ai.RoleChat] = ai.Budget{Mode: ai.BudgetUnits, Limit: 1e6}
	if c, err = e.svc.UpdateConnection(ctx, c.ID, ai.ConnectionInput{ConfirmExternal: true, Budgets: budgets}); err != nil || !c.ExternalConfirmed {
		t.Fatalf("confirmed: %+v, %v", c, err)
	}
	e.res.Set("other.example.test", "203.0.113.6")
	if c, err = e.svc.UpdateConnection(ctx, c.ID, ai.ConnectionInput{BaseURL: ptr("https://other.example.test/v1")}); err != nil || c.ExternalConfirmed {
		t.Errorf("a new external URL must be confirmed again: %+v, %v", c, err)
	}
	if c, err = e.svc.UpdateConnection(ctx, c.ID, ai.ConnectionInput{BaseURL: ptr("http://127.0.0.1:1/v1")}); err != nil || c.Locality != netguard.Local {
		t.Errorf("back to local: %+v, %v", c, err)
	}
}

func TestDenyRefusesExternalAddresses(t *testing.T) {
	e := newEnv(t, func(c *ai.Config) { c.External = "deny" })
	e.res.Set("api.example.test", "203.0.113.5")
	_, err := e.svc.CreateConnection(context.Background(), ai.ConnectionInput{Name: ptr("Cloud"), Preset: "openai", BaseURL: ptr("https://api.example.test/v1")})
	wantAppErr(t, err, apperr.Invalid, "external_denied")
}

func TestCreateModelLayersTheProfile(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	m := e.model(c.ID, fakeai.EmbedModel, ai.RoleEmbed)
	if m.Family != "" || m.Missing || m.Failing || m.Adapters[ai.RoleEmbed] != catalog.AdapterOpenAI || len(m.Probes) != 0 {
		t.Errorf("fake-embed = %+v", m)
	}
	q, err := e.svc.CreateModel(ctx, ai.ModelInput{ConnectionID: c.ID, Name: "Qwen/Qwen3-Embedding-8B", Roles: []ai.Role{ai.RoleEmbed},
		Manual: &catalog.Profile{Embed: &catalog.EmbedProfile{OutputDimension: ptr(1024)}}})
	if err != nil {
		t.Fatal(err)
	}
	if q.Family != "qwen3-embedding-8b" || *q.Profile.Embed.Dimension != 4096 || *q.Profile.Embed.OutputDimension != 1024 ||
		q.Sources["embed.dimension"] != catalog.SourceCatalog || q.Sources["embed.output_dimension"] != catalog.SourceManual {
		t.Errorf("qwen = %+v", q)
	}
	_, err = e.svc.CreateModel(ctx, ai.ModelInput{ConnectionID: c.ID, Name: "Qwen/Qwen3-Embedding-8B", Roles: []ai.Role{ai.RoleEmbed}})
	wantAppErr(t, err, apperr.Conflict, "model_conflict")
	_, err = e.svc.CreateModel(ctx, ai.ModelInput{ConnectionID: c.ID, Name: "big", Roles: []ai.Role{ai.RoleEmbed},
		Manual: &catalog.Profile{Embed: &catalog.EmbedProfile{Dimension: ptr(768), OutputDimension: ptr(1024)}}})
	wantAppErr(t, err, apperr.Invalid, "invalid_profile")
}

func TestModelRolesMustBeServed(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	fake := e.fakeConn("Fake")
	rr, err := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Reranker"), Preset: "rerank-http", BaseURL: ptr("http://127.0.0.1:1")})
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		in   ai.ModelInput
		code string
	}{
		{"role the preset lacks", ai.ModelInput{ConnectionID: rr.ID, Name: "m", Roles: []ai.Role{ai.RoleChat}}, "role_not_served"},
		{"adapter on the wrong role", ai.ModelInput{ConnectionID: fake.ID, Name: "m", Roles: []ai.Role{ai.RoleChat},
			Adapters: map[ai.Role]string{ai.RoleChat: catalog.AdapterRerankHTTP}}, "invalid_adapter"},
		{"rerank via chat without chat", ai.ModelInput{ConnectionID: rr.ID, Name: "m", Roles: []ai.Role{ai.RoleRerank},
			Adapters: map[ai.Role]string{ai.RoleRerank: catalog.AdapterRerankLLM}}, "invalid_adapter"},
		{"no roles", ai.ModelInput{ConnectionID: fake.ID, Name: "m"}, "invalid_roles"},
		{"unknown role", ai.ModelInput{ConnectionID: fake.ID, Name: "m", Roles: []ai.Role{"tts"}}, "invalid_roles"},
		{"unknown connection", ai.ModelInput{ConnectionID: uuid.Must(uuid.NewV7()), Name: "m", Roles: []ai.Role{ai.RoleChat}}, "unknown_connection"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := e.svc.CreateModel(ctx, tc.in)
			wantAppErr(t, err, apperr.Invalid, tc.code)
		})
	}
	m := e.model(fake.ID, fakeai.RerankModel, ai.RoleRerank)
	if m.Adapters[ai.RoleRerank] != catalog.AdapterRerankHTTP {
		t.Errorf("override = %+v", m.Adapters)
	}
}

func TestBoundModelsAndConnectionsAreProtected(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	m := e.model(c.ID, fakeai.ChatModel, ai.RoleChat, ai.RoleVision)
	ai.BindForTest(t, e.svc, ai.RoleChat, m.ID)
	_, err := e.svc.UpdateModel(ctx, m.ID, ai.ModelInput{Roles: []ai.Role{ai.RoleVision}})
	wantAppErr(t, err, apperr.Conflict, "role_bound")
	wantAppErr(t, e.svc.DeleteModel(ctx, m.ID), apperr.Conflict, "model_in_use")
	wantAppErr(t, e.svc.DeleteConnection(ctx, c.ID), apperr.Conflict, "connection_in_use")
	if _, err := e.svc.UpdateModel(ctx, m.ID, ai.ModelInput{Roles: []ai.Role{ai.RoleChat}}); err != nil {
		t.Errorf("dropping a role that is not bound: %v", err)
	}
	other := e.fakeConn("Other")
	e.model(other.ID, fakeai.EmbedModel, ai.RoleEmbed)
	if err := e.svc.DeleteConnection(ctx, other.ID); err != nil {
		t.Fatal(err)
	}
	if got := e.svc.Models(&other.ID); len(got) != 0 {
		t.Errorf("the models of a deleted connection must go: %+v", got)
	}
	wantAppErr(t, e.svc.DeleteConnection(ctx, other.ID), apperr.NotFound, "not_found")
}

func TestDiscoverModels(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	e.model(c.ID, fakeai.ChatModel, ai.RoleChat)
	got, err := e.svc.DiscoverModels(ctx, c.ID)
	if err != nil || len(got) != 5 {
		t.Fatalf("got %+v, %v", got, err)
	}
	if got[0].Name != fakeai.ChatModel || !got[0].Registered || got[1].Registered || got[1].Family != "" {
		t.Errorf("listing = %+v", got)
	}
	rr, _ := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Reranker"), Preset: "rerank-http", BaseURL: ptr("http://127.0.0.1:1")})
	_, err = e.svc.DiscoverModels(ctx, rr.ID)
	wantAppErr(t, err, apperr.Invalid, "discovery_unsupported")
	e.refuse.Store(true)
	_, err = e.svc.DiscoverModels(ctx, c.ID)
	wantAppErr(t, err, apperr.Unavailable, "discovery_failed")
}

func TestQueryUnderstandingFollowsTheLocalityOfChat(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	if s := e.svc.Settings(); s.QueryUnderstanding != "auto" || s.Effective || e.svc.QueryUnderstandingEnabled() {
		t.Errorf("unbound: %+v", s)
	}
	local := e.fakeConn("Local")
	e.ready(ai.RoleChat, local.ID, fakeai.ChatModel)
	if !e.svc.QueryUnderstandingEnabled() {
		t.Error("auto with a local chat must be on")
	}
	for _, step := range []struct {
		mode string
		want bool
	}{{"off", false}, {"on", true}, {"auto", true}} {
		s, err := e.svc.SetQueryUnderstanding(ctx, step.mode)
		if err != nil || s.QueryUnderstanding != step.mode || s.Effective != step.want || e.svc.QueryUnderstandingEnabled() != step.want {
			t.Errorf("%s: %+v, %v", step.mode, s, err)
		}
	}
	_, err := e.svc.SetQueryUnderstanding(ctx, "sometimes")
	wantAppErr(t, err, apperr.Invalid, "invalid_setting")

	e.res.Set("api.example.test", "203.0.113.5")
	ext, err := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Cloud"), Preset: "openai-compatible",
		BaseURL: ptr("http://api.example.test/v1"), ConfirmExternal: true, Budgets: allBudgets(ai.BudgetUnlimited)})
	if err != nil {
		t.Fatal(err)
	}
	m := e.model(ext.ID, fakeai.ChatModel, ai.RoleChat)
	ai.BindForTest(t, e.svc, ai.RoleChat, m.ID)
	ai.ProbeForTest(t, e.svc, m.ID, ai.RoleChat, ai.ProbePassed)
	if !e.svc.Status(ai.RoleChat).Available || e.svc.QueryUnderstandingEnabled() {
		t.Error("auto with an external chat must be off")
	}
	if _, err := e.svc.SetQueryUnderstanding(ctx, "on"); err != nil || !e.svc.QueryUnderstandingEnabled() {
		t.Errorf("on must win over the locality: %v", err)
	}
}

// A key sealed under another SFM_SECRET_KEY does not open: the connection shows as down with the
// reason, and its roles are unavailable.
func TestAKeyThatDoesNotOpenTakesTheConnectionDown(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c, err := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Fake"), Preset: "openai-compatible",
		BaseURL: ptr(e.fake.URL()), APIKey: ptr("sk-old")})
	if err != nil {
		t.Fatal(err)
	}
	e.ready(ai.RoleChat, c.ID, fakeai.ChatModel)
	other, err := secrets.New(bytes.Repeat([]byte{9}, 32))
	if err != nil {
		t.Fatal(err)
	}
	deps := e.deps
	deps.Keyring = other
	moved, err := ai.New(e.cfg, deps)
	if err != nil {
		t.Fatal(err)
	}
	if s := moved.Status(ai.RoleChat); s.Available || s.Reason != ai.ReasonConnectionDown {
		t.Errorf("status = %+v", s)
	}
	if got, _ := moved.Connection(c.ID); got.Health != ai.HealthDown || got.HealthError != "the stored key cannot be decrypted; enter it again" {
		t.Errorf("connection = %+v", got)
	}
}

func TestExtraHeadersAreCanonicalUniqueAndRemovable(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_, err := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Dup"), Preset: "openai-compatible", BaseURL: ptr(e.fake.URL()),
		ExtraHeaders: &map[string]string{"x-tenant": "a", "X-TENANT": "b"}})
	wantAppErr(t, err, apperr.Invalid, "invalid_header")
	c, err := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Ok"), Preset: "openai-compatible", BaseURL: ptr(e.fake.URL()),
		ExtraHeaders: &map[string]string{"x-b": "2", "x-a": "1"}})
	if err != nil || !slices.Equal(c.ExtraHeaderNames, []string{"X-A", "X-B"}) {
		t.Fatalf("connection = %+v, %v", c, err)
	}
	if c, err = e.svc.UpdateConnection(ctx, c.ID, ai.ConnectionInput{ExtraHeaders: &map[string]string{}}); err != nil || len(c.ExtraHeaderNames) != 0 {
		t.Errorf("removing all = %+v, %v", c, err)
	}
}

func TestQueryUnderstandingNeedsAnAvailableChat(t *testing.T) {
	e := newEnv(t)
	if s, err := e.svc.SetQueryUnderstanding(context.Background(), "on"); err != nil || s.Effective {
		t.Errorf("on without a chat model: %+v, %v", s, err)
	}
}
