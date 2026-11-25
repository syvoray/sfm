// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/fakeai"
	"github.com/syvoray/sfm/server/internal/httpapi"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

// newAIEnv is the API with an AI service whose five roles are bound to a fake provider. The service
// keeps its tables in a database of its own.
func newAIEnv(t *testing.T) (*testEnv, *ai.Service, *fakeai.Server) {
	t.Helper()
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)
	if _, err := store.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	svc, fake := fakeai.NewService(t, st)
	return newTestEnv(t, func(d *httpapi.Deps) { d.AI = svc }), svc, fake
}

func aiDecode[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("status %d, body %s: %v", rec.Code, rec.Body, err)
	}
	return v
}

func sameJSON(a, b []byte) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}

func TestAIStatusIsVisibleToEveryUserAndMatchesTheEvent(t *testing.T) {
	e, svc, _ := newAIEnv(t)
	admin := e.setup()
	user := e.addUser(admin.AccessToken, "reader@example.test")
	rec := e.call("GET", "/v1/ai/status", user.AccessToken, nil)
	want, _ := json.Marshal(svc.StatusPayload())
	if rec.Code != 200 || !sameJSON(rec.Body.Bytes(), want) {
		t.Errorf("status %d, body %s\nwant %s", rec.Code, rec.Body, want)
	}
	if rec := e.call("GET", "/v1/ai/status", "", nil); rec.Code != 401 {
		t.Errorf("anonymous: %d", rec.Code)
	}
}

func TestAIAdminRoutesNeedAnAdmin(t *testing.T) {
	e, svc, _ := newAIEnv(t)
	admin := e.setup()
	user := e.addUser(admin.AccessToken, "reader@example.test")
	for _, r := range [][2]string{{"GET", "/v1/admin/ai/presets"}, {"GET", "/v1/admin/ai/connections"}, {"GET", "/v1/admin/ai/models"},
		{"GET", "/v1/admin/ai/roles"}, {"GET", "/v1/admin/ai/usage"}, {"GET", "/v1/admin/ai/settings"}, {"DELETE", "/v1/admin/ai/roles/chat"}} {
		rec := e.call(r[0], r[1], user.AccessToken, nil)
		if rec.Code != 403 || !strings.HasPrefix(rec.Header().Get("Content-Type"), "application/problem+json") {
			t.Errorf("%s %s as a user: %d %s", r[0], r[1], rec.Code, rec.Header().Get("Content-Type"))
		}
	}
	if !svc.Status(ai.RoleChat).Bound {
		t.Error("a refused request changed something")
	}
}

func TestAIConnectionsOverHTTP(t *testing.T) {
	e, _, fake := newAIEnv(t)
	admin := e.setup().AccessToken
	rec := e.call("POST", "/v1/admin/ai/connections", admin, map[string]any{"name": "Second", "preset": "openai-compatible",
		"base_url": fake.URL(), "api_key": "sk-secret-1", "extra_headers": map[string]string{"X-Tenant": "acme"}})
	if rec.Code != 201 {
		t.Fatalf("create: %d %s", rec.Code, rec.Body)
	}
	if bytes.Contains(rec.Body.Bytes(), []byte("sk-secret-1")) || bytes.Contains(rec.Body.Bytes(), []byte("acme")) {
		t.Errorf("a secret came back: %s", rec.Body)
	}
	c := aiDecode[gen.AiConnection](t, rec)
	if !c.HasCredential || c.Locality != "local" || !slices.Equal(c.ExtraHeaderNames, []string{"X-Tenant"}) || c.Health != "unknown" || c.MaxConcurrency != 4 {
		t.Errorf("connection = %+v", c)
	}
	list := e.call("GET", "/v1/admin/ai/connections", admin, nil)
	if got := aiDecode[gen.AiConnectionList](t, list); len(got.Items) != 2 || bytes.Contains(list.Body.Bytes(), []byte("sk-secret-1")) {
		t.Errorf("list = %s", list.Body)
	}
	id := c.Id.String()
	if got := aiDecode[gen.AiConnection](t, e.call("PATCH", "/v1/admin/ai/connections/"+id, admin, map[string]any{"name": "Renamed", "requests_per_minute": 60})); got.Name != "Renamed" || got.RequestsPerMinute != 60 {
		t.Errorf("patched = %+v", got)
	}
	found := aiDecode[gen.AiDiscoveredModelList](t, e.call("POST", "/v1/admin/ai/connections/"+id+"/discover", admin, nil))
	if len(found.Items) != 5 || found.Items[0].Name != fakeai.ChatModel || found.Items[0].Registered {
		t.Errorf("discovered = %+v", found.Items)
	}
	bad := e.call("POST", "/v1/admin/ai/connections", admin, map[string]any{"name": "Bad", "preset": "acme"})
	if bad.Code != 422 || !strings.Contains(bad.Body.String(), `"code":"unknown_preset"`) {
		t.Errorf("unknown preset: %d %s", bad.Code, bad.Body)
	}
	if rec := e.call("DELETE", "/v1/admin/ai/connections/"+id, admin, nil); rec.Code != 204 {
		t.Errorf("delete: %d %s", rec.Code, rec.Body)
	}
	if rec := e.call("GET", "/v1/admin/ai/connections/"+id, admin, nil); rec.Code != 404 {
		t.Errorf("deleted: %d", rec.Code)
	}
}

func TestAIModelsProbesAndRolesOverHTTP(t *testing.T) {
	e, _, fake := newAIEnv(t)
	admin := e.setup().AccessToken
	conn := aiDecode[gen.AiConnection](t, e.call("POST", "/v1/admin/ai/connections", admin, map[string]any{"name": "Second", "preset": "openai-compatible", "base_url": fake.URL()}))
	rec := e.call("POST", "/v1/admin/ai/models", admin, map[string]any{"connection_id": conn.Id, "name": fakeai.EmbedModel, "roles": []string{"embed"}})
	if rec.Code != 201 {
		t.Fatalf("create model: %d %s", rec.Code, rec.Body)
	}
	m := aiDecode[gen.AiModel](t, rec)
	if m.Adapters["embed"] != "openai" || len(m.Probes) != 0 || m.Family != "" {
		t.Errorf("model = %+v", m)
	}
	mid := m.Id.String()
	probe := aiDecode[gen.AiProbe](t, e.call("POST", "/v1/admin/ai/models/"+mid+"/probe", admin, map[string]any{"role": "embed"}))
	if probe.Outcome != "passed" || len(probe.Checks) != 3 {
		t.Errorf("probe = %+v", probe)
	}
	patched := aiDecode[gen.AiModel](t, e.call("PATCH", "/v1/admin/ai/models/"+mid, admin, map[string]any{"manual_profile": map[string]any{"embed": map[string]any{"output_dimension": 32}}}))
	if patched.ProfileSources["embed.output_dimension"] != "manual" || patched.ProfileSources["embed.dimension"] != "probe" {
		t.Errorf("sources = %v", patched.ProfileSources)
	}
	preview := aiDecode[gen.AiRolePreview](t, e.call("POST", "/v1/admin/ai/roles/embed/preview", admin, map[string]any{"model_id": m.Id}))
	if preview.External || len(preview.Sends) != 2 || preview.Estimate.Unit != "tokens" {
		t.Errorf("preview = %+v", preview)
	}
	bound := aiDecode[gen.AiRoleBinding](t, e.call("PUT", "/v1/admin/ai/roles/embed", admin, map[string]any{"model_id": m.Id, "concurrency": 3}))
	if !bound.Status.Available || *bound.ModelId != m.Id || bound.Concurrency != 3 {
		t.Errorf("binding = %+v", bound)
	}
	roles := aiDecode[gen.AiRoleBindingList](t, e.call("GET", "/v1/admin/ai/roles", admin, nil))
	var order []string
	for _, r := range roles.Items {
		order = append(order, string(r.Role))
	}
	if !slices.Equal(order, []string{"chat", "vision", "asr", "embed", "rerank"}) || len(roles.Items[0].Uses) != 3 {
		t.Errorf("roles = %+v", roles.Items)
	}
	if rec := e.call("DELETE", "/v1/admin/ai/roles/embed", admin, nil); rec.Code != 204 {
		t.Errorf("unbind: %d", rec.Code)
	}
	status := aiDecode[gen.AiStatus](t, e.call("GET", "/v1/ai/status", admin, nil))
	if status.Roles[3].Role != "embed" || status.Roles[3].Bound || status.Roles[3].Reason == nil || *status.Roles[3].Reason != "not_configured" {
		t.Errorf("status = %+v", status.Roles[3])
	}
	if rec := e.call("DELETE", "/v1/admin/ai/models/"+mid, admin, nil); rec.Code != 204 {
		t.Errorf("delete model: %d %s", rec.Code, rec.Body)
	}
}

func TestAIUsageAndSettingsOverHTTP(t *testing.T) {
	e, svc, _ := newAIEnv(t)
	admin := e.setup().AccessToken
	if _, err := svc.Chat(context.Background(), ai.RoleChat, ai.ChatRequest{Background: true,
		Messages: []ai.Message{{Role: "user", Parts: []ai.Part{{Text: "hello"}}}}}); err != nil {
		t.Fatal(err)
	}
	report := aiDecode[gen.AiUsageReport](t, e.call("GET", "/v1/admin/ai/usage", admin, nil))
	found := false
	for _, it := range report.Items {
		found = found || (it.Role == "chat" && it.Background && it.Requests == 1)
	}
	if !found || report.Budgets == nil {
		t.Errorf("usage = %+v", report)
	}
	if rec := e.call("GET", "/v1/admin/ai/usage?from=2026-11-30&to=2026-11-01", admin, nil); rec.Code != 422 || !strings.Contains(rec.Body.String(), "invalid_range") {
		t.Errorf("reversed range: %d %s", rec.Code, rec.Body)
	}
	s := aiDecode[gen.AiSettings](t, e.call("GET", "/v1/admin/ai/settings", admin, nil))
	if s.QueryUnderstanding != "auto" || !s.QueryUnderstandingEffective {
		t.Errorf("settings = %+v", s)
	}
	s = aiDecode[gen.AiSettings](t, e.call("PUT", "/v1/admin/ai/settings", admin, map[string]any{"query_understanding": "off"}))
	if s.QueryUnderstanding != "off" || s.QueryUnderstandingEffective {
		t.Errorf("after off = %+v", s)
	}
	if st := aiDecode[gen.AiStatus](t, e.call("GET", "/v1/ai/status", admin, nil)); st.QueryUnderstanding {
		t.Error("the status must follow the switch")
	}
	if rec := e.call("PUT", "/v1/admin/ai/settings", admin, map[string]any{"query_understanding": "sometimes"}); rec.Code != 422 {
		t.Errorf("bad mode: %d", rec.Code)
	}
}

func TestAIPresetsOverHTTP(t *testing.T) {
	e, _, _ := newAIEnv(t)
	admin := e.setup().AccessToken
	list := aiDecode[gen.AiPresetList](t, e.call("GET", "/v1/admin/ai/presets", admin, nil))
	if len(list.Items) != 24 || list.Items[0].Tier != 1 || list.Items[len(list.Items)-1].Tier != 0 {
		t.Fatalf("%d presets", len(list.Items))
	}
	byID := map[string]gen.AiPreset{}
	for _, p := range list.Items {
		byID[p.Id] = p
	}
	or := byID["openrouter"]
	if or.PrivacyNote == nil || !or.DiscoversModels || or.Roles[len(or.Roles)-1].Role != "rerank" || or.Roles[len(or.Roles)-1].Adapter != "rerank-http" {
		t.Errorf("openrouter = %+v", or)
	}
	if !byID["ollama"].LoadOnDemand || byID["tei"].DiscoversModels {
		t.Errorf("ollama = %+v, tei = %+v", byID["ollama"], byID["tei"])
	}
}

// --- beyond the plan's tests ------------------------------------------------------------------------

// Every AI route, its success and some of its errors, validated against the contract.
func TestAIResponsesMatchContract(t *testing.T) {
	e, _, fake := newAIEnv(t)
	admin := e.setup()
	tok := admin.AccessToken
	user := e.addUser(tok, "reader@example.test").AccessToken
	e.checked("GET", "/v1/ai/status", user, nil)
	e.checked("GET", "/v1/admin/ai/presets", user, nil) // 403
	e.checked("GET", "/v1/admin/ai/presets", tok, nil)
	e.checked("GET", "/v1/admin/ai/connections", tok, nil)
	c := aiDecode[gen.AiConnection](t, e.checked("POST", "/v1/admin/ai/connections", tok, map[string]any{
		"name": "Second", "preset": "openai-compatible", "base_url": fake.URL(), "api_key": "sk-1",
		"extra_headers": map[string]string{"x-tenant": "acme"}, "options": map[string]any{"embed": map[string]any{"max_batch": 8}},
		"budgets":         map[string]any{"chat": map[string]any{"mode": "units", "limit": 1000}, "embed": map[string]any{"mode": "unlimited"}},
		"max_concurrency": 2, "requests_per_minute": 30}))
	cid := c.Id.String()
	e.checked("GET", "/v1/admin/ai/connections/"+cid, tok, nil)
	e.checked("GET", "/v1/admin/ai/connections/"+uuidString(), tok, nil) // 404
	e.checked("PATCH", "/v1/admin/ai/connections/"+cid, tok, map[string]any{"enabled": true})
	e.checked("POST", "/v1/admin/ai/connections/"+cid+"/discover", tok, nil)
	m := aiDecode[gen.AiModel](t, e.checked("POST", "/v1/admin/ai/models", tok, map[string]any{"connection_id": c.Id, "name": fakeai.RerankModel,
		"roles": []string{"rerank"}, "adapters": map[string]string{"rerank": "rerank-http"},
		"manual_profile": map[string]any{"price": map[string]any{"per_1k_documents": 0.5}}}))
	mid := m.Id.String()
	e.checked("GET", "/v1/admin/ai/models", tok, nil)
	e.checked("GET", "/v1/admin/ai/models?connection_id="+cid, tok, nil)
	e.checked("PATCH", "/v1/admin/ai/models/"+mid, tok, map[string]any{"manual_profile": map[string]any{"rerank": map[string]any{"max_docs": 16}}})
	e.checked("POST", "/v1/admin/ai/models/"+mid+"/probe", tok, map[string]any{"role": "rerank"})
	e.checked("POST", "/v1/admin/ai/roles/rerank/preview", tok, map[string]any{"model_id": m.Id})
	e.checked("PUT", "/v1/admin/ai/roles/rerank", tok, map[string]any{"model_id": m.Id, "concurrency": 2})
	e.checked("PUT", "/v1/admin/ai/roles/chat", tok, map[string]any{"model_id": m.Id}) // 422 role_not_served
	e.checked("GET", "/v1/admin/ai/roles", tok, nil)
	usage := aiDecode[gen.AiUsageReport](t, e.checked("GET", "/v1/admin/ai/usage", tok, nil))
	if len(usage.Budgets) != 2 {
		t.Errorf("budgets = %+v", usage.Budgets)
	}
	for _, b := range usage.Budgets {
		if (b.Mode == "unlimited") != (b.Limit == nil) {
			t.Errorf("budget %+v: only an unlimited one has no limit", b)
		}
	}
	e.checked("GET", "/v1/admin/ai/usage?from=2026-11-30&to=2026-11-01", tok, nil) // 422
	e.checked("GET", "/v1/admin/ai/settings", tok, nil)
	e.checked("PUT", "/v1/admin/ai/settings", tok, map[string]any{"query_understanding": "on"})
	e.checked("DELETE", "/v1/admin/ai/roles/rerank", tok, nil)
	e.checked("DELETE", "/v1/admin/ai/models/"+mid, tok, nil)
	e.checked("DELETE", "/v1/admin/ai/connections/"+cid, tok, nil)
	e.checked("GET", "/v1/ai/status", tok, nil)
}

func uuidString() string { return "0190f5c4-0000-7000-8000-000000000000" }

// Bindings with overrides, an external connection's preview and its confirmations, over HTTP.
func TestAIBindingsWithOverridesOverHTTP(t *testing.T) {
	e, _, _ := newAIEnv(t)
	tok := e.setup().AccessToken
	roles := aiDecode[gen.AiRoleBindingList](t, e.call("GET", "/v1/admin/ai/roles", tok, nil))
	chat := *roles.Items[0].ModelId
	rec := e.checked("PUT", "/v1/admin/ai/roles/chat", tok, map[string]any{"model_id": chat,
		"uses": map[string]any{"ask": map[string]any{"reasoning": "high", "temperature": 0.7}, "query": map[string]any{"timeout_ms": 900}}})
	b := aiDecode[gen.AiRoleBinding](t, rec)
	ask, query := b.Uses["ask"], b.Uses["query"]
	if rec.Code != 200 || ask.Reasoning == nil || *ask.Reasoning != "high" || *ask.Temperature != 0.7 || *ask.MaxOutputTokens != 1024 ||
		*query.TimeoutMs != 900 || len(b.Uses) != 3 {
		t.Errorf("binding = %d %+v", rec.Code, b)
	}
	bad := e.call("PUT", "/v1/admin/ai/roles/chat", tok, map[string]any{"model_id": chat, "uses": map[string]any{"describe_image": map[string]any{}}})
	if bad.Code != 422 || !strings.Contains(bad.Body.String(), `"code":"invalid_uses"`) {
		t.Errorf("a use of another role: %d %s", bad.Code, bad.Body)
	}
	if rec := e.call("PUT", "/v1/admin/ai/roles/tts", tok, map[string]any{"model_id": chat}); rec.Code != 422 || !strings.Contains(rec.Body.String(), `"code":"invalid_roles"`) {
		t.Errorf("unknown role: %d %s", rec.Code, rec.Body)
	}
}

func TestAIRequestConversions(t *testing.T) {
	e, _, fake := newAIEnv(t)
	tok := e.setup().AccessToken
	c := aiDecode[gen.AiConnection](t, e.call("POST", "/v1/admin/ai/connections", tok, map[string]any{"name": "Keyed", "preset": "openai-compatible",
		"base_url": fake.URL(), "api_key": "sk-1"}))
	if !c.HasCredential {
		t.Fatalf("connection = %+v", c)
	}
	id := c.Id.String()
	if got := aiDecode[gen.AiConnection](t, e.call("PATCH", "/v1/admin/ai/connections/"+id, tok, map[string]any{"name": "", "base_url": ""})); got.Name != "Keyed" || got.BaseUrl != fake.URL() {
		t.Errorf("empty name and base_url are absent: %+v", got)
	}
	if got := aiDecode[gen.AiConnection](t, e.call("PATCH", "/v1/admin/ai/connections/"+id, tok, map[string]any{"api_key": ""})); got.HasCredential {
		t.Errorf("an empty api_key removes the key: %+v", got)
	}
	rec := e.call("POST", "/v1/admin/ai/models", tok, map[string]any{"connection_id": c.Id, "name": "m", "roles": []string{"chat"},
		"adapters": map[string]string{"tts": "openai"}})
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), `"code":"invalid_roles"`) {
		t.Errorf("an adapter for an unknown role: %d %s", rec.Code, rec.Body)
	}
	rec = e.call("POST", "/v1/admin/ai/models", tok, map[string]any{"connection_id": c.Id, "name": "m", "roles": []string{"chat"},
		"adapters": map[string]string{"chat": "acme"}})
	if rec.Code != 422 || !strings.Contains(rec.Body.String(), `"code":"invalid_adapter"`) {
		t.Errorf("an unknown adapter: %d %s", rec.Code, rec.Body)
	}
	report := aiDecode[gen.AiUsageReport](t, e.call("GET", "/v1/admin/ai/usage?from="+time.Now().UTC().Format(time.DateOnly), tok, nil))
	if len(report.Items) == 0 {
		t.Errorf("from today to today holds the probes of the fake service: %+v", report)
	}
}

func TestAIRoutesWithoutTheAILayer(t *testing.T) {
	e := newTestEnv(t)
	tok := e.setup().AccessToken
	for _, target := range []string{"/v1/ai/status", "/v1/admin/ai/roles"} {
		if rec := e.call("GET", target, tok, nil); rec.Code != 503 || !strings.Contains(rec.Body.String(), `"code":"ai_unavailable"`) {
			t.Errorf("%s: %d %s", target, rec.Code, rec.Body)
		}
	}
}

// Without from and to, the report covers today and the 29 days before it (UTC).
func TestAIUsageDefaultsToThirtyDays(t *testing.T) {
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)
	if _, err := store.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	svc, _ := fakeai.NewService(t, st)
	e := newTestEnv(t, func(d *httpapi.Deps) { d.AI = svc })
	tok := e.setup().AccessToken
	conn, model := svc.Connections()[0].ID, svc.Models(nil)[0].ID
	today := time.Now().UTC().Truncate(24 * time.Hour)
	for _, back := range []int{29, 30} {
		if _, err := st.Pool().Exec(ctx, `INSERT INTO ai_usage (day, connection_id, model_id, role, background, requests,
			input_tokens, output_tokens, audio_seconds, documents, estimated_cost) VALUES ($1, $2, $3, 'chat', true, $4, 0, 0, 0, 0, 0)`,
			today.AddDate(0, 0, -back), conn, model, back); err != nil {
			t.Fatal(err)
		}
	}
	report := aiDecode[gen.AiUsageReport](t, e.call("GET", "/v1/admin/ai/usage", tok, nil))
	var requests []int64
	for _, it := range report.Items {
		if it.Background {
			requests = append(requests, it.Requests)
		}
	}
	if !slices.Equal(requests, []int64{29}) {
		t.Errorf("background rows = %v, want only the one of 29 days ago", requests)
	}
}

// --- final review fixes -----------------------------------------------------------------------------

// A manual profile whose reasoning level is not an object is the client's mistake, not a 500.
func TestAIProfileWithAMalformedReasoningIsRefused(t *testing.T) {
	e, svc, _ := newAIEnv(t)
	tok := e.setup().AccessToken
	m := svc.Models(nil)[0]
	rec := e.checked("PATCH", "/v1/admin/ai/models/"+m.ID.String(), tok, map[string]any{
		"manual_profile": map[string]any{"chat": map[string]any{"reasoning": map[string]any{"off": "none"}}}})
	if rec.Code != 400 && rec.Code != 422 {
		t.Errorf("status %d %s", rec.Code, rec.Body)
	}
}
