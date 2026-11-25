// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/adapters"
	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/fakeai"
)

func checkNames(p ai.Probe) []string {
	var out []string
	for _, c := range p.Checks {
		out = append(out, c.Name)
	}
	return out
}

func TestProbePassesAgainstFakeAI(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	cases := []struct {
		role     ai.Role
		model    string
		checks   []string
		measured string
	}{
		{ai.RoleChat, fakeai.ChatModel, []string{"structured_output", "context"}, `{"chat":{"context_tokens":32768,"structured_output":"json_schema"}}`},
		{ai.RoleVision, fakeai.VisionModel, []string{"image_number", "structured_output"}, `{"chat":{"images":true,"structured_output":"json_schema"}}`},
		{ai.RoleEmbed, fakeai.EmbedModel, []string{"dimension", "non_zero", "similar_closer"}, `{"embed":{"dimension":64}}`},
		{ai.RoleRerank, fakeai.RerankModel, []string{"relevant_first", "separates"}, `{"rerank":{"cutoff":0.2}}`},
		{ai.RoleASR, fakeai.ASRModel, []string{"words"}, `{}`},
	}
	for _, tc := range cases {
		t.Run(string(tc.role), func(t *testing.T) {
			m := e.model(c.ID, tc.model, tc.role)
			p, err := e.svc.Probe(ctx, m.ID, tc.role)
			if err != nil || p.Outcome != ai.ProbePassed || p.Error != "" || p.Role != tc.role || p.ModelID != m.ID {
				t.Fatalf("probe = %+v, %v", p, err)
			}
			if got := checkNames(p); !slices.Equal(got, tc.checks) {
				t.Errorf("checks = %v, want %v", got, tc.checks)
			}
			got, _ := json.Marshal(p.Measured)
			if string(got) != tc.measured {
				t.Errorf("measured = %s, want %s", got, tc.measured)
			}
			stored, _ := e.svc.Model(m.ID)
			if len(stored.Probes) != 1 || stored.Probes[0].ID != p.ID {
				t.Errorf("stored probes = %+v", stored.Probes)
			}
			ai.BindForTest(t, e.svc, tc.role, m.ID)
			if s := e.svc.Status(tc.role); !s.Available {
				t.Errorf("status after a passed probe = %+v", s)
			}
		})
	}
	chat := e.svc.Models(&c.ID)[0]
	if chat.Sources["chat.context_tokens"] != catalog.SourceProbe || chat.Sources["chat.structured_output"] != catalog.SourceProbe {
		t.Errorf("sources = %v", chat.Sources)
	}
}

// truncatingRuntime is an OpenAI-compatible server that behaves like a runtime with a 4096-token window
// that cuts prompts in silence: it keeps only the last 12288 bytes. JSON requests get a valid city.
func truncatingRuntime(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"small"}]}`)
			return
		}
		var req struct {
			ResponseFormat *struct {
				Type string `json:"type"`
			} `json:"response_format"`
			Messages []struct {
				Content any `json:"content"`
			} `json:"messages"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		var prompt string
		for _, m := range req.Messages {
			if s, ok := m.Content.(string); ok {
				prompt += s
			}
		}
		if len(prompt) > 12288 {
			prompt = prompt[len(prompt)-12288:]
		}
		reply := "I don't know."
		switch {
		case req.ResponseFormat != nil:
			reply = `{"city":"Paris","country":"France","population_millions":2.1}`
		case strings.Contains(prompt, "731902"):
			reply = "731902"
		}
		_, _ = fmt.Fprintf(w, `{"id":"x","object":"chat.completion","model":"small","choices":[{"index":0,"finish_reason":"stop",`+
			`"message":{"role":"assistant","content":%q}}],"usage":{"prompt_tokens":%d,"completion_tokens":3}}`, reply, len(prompt)/3)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestContextProbeDetectsSilentTruncation(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	srv := truncatingRuntime(t)
	c, err := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Small"), Preset: "openai-compatible", BaseURL: ptr(srv.URL + "/v1")})
	if err != nil {
		t.Fatal(err)
	}
	m := e.model(c.ID, "small", ai.RoleChat)
	p, err := e.svc.Probe(ctx, m.ID, ai.RoleChat)
	if err != nil || p.Outcome != ai.ProbeFailed || !strings.Contains(p.Error, "cut") || !strings.Contains(p.Error, "chat.context_tokens") {
		t.Fatalf("probe = %+v, %v", p, err)
	}
	if p.Checks[0].Name != "structured_output" || !p.Checks[0].OK || p.Checks[1].Name != "context" || p.Checks[1].OK {
		t.Errorf("checks = %+v", p.Checks)
	}
	if p.Measured.Chat != nil && p.Measured.Chat.ContextTokens != nil {
		t.Error("a failed context check must not record a window")
	}
	fixed, err := e.svc.CreateModel(ctx, ai.ModelInput{ConnectionID: c.ID, Name: "small-4k", Roles: []ai.Role{ai.RoleChat},
		Manual: &catalog.Profile{Chat: &catalog.ChatProfile{ContextTokens: ptr(4096)}}})
	if err != nil {
		t.Fatal(err)
	}
	if p, _ := e.svc.Probe(ctx, fixed.ID, ai.RoleChat); p.Outcome != ai.ProbePassed {
		t.Errorf("with the real window in the manual profile: %+v", p)
	}
}

func TestContextProbeRejectedByTheProviderFails(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		if bytes.Contains(b, []byte("response_format")) {
			_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"content":"{\"city\":\"Paris\",\"country\":\"France\",\"population_millions\":2}"}}],"usage":{"prompt_tokens":40,"completion_tokens":20}}`)
			return
		}
		w.WriteHeader(400)
		_, _ = io.WriteString(w, `{"object":"error","message":"This model's maximum context length is 8192 tokens.","type":"BadRequestError","code":400}`)
	}))
	defer srv.Close()
	c, _ := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("vLLM"), Preset: "openai-compatible", BaseURL: ptr(srv.URL)})
	m := e.model(c.ID, "qwen", ai.RoleChat)
	p, err := e.svc.Probe(ctx, m.ID, ai.RoleChat)
	if err != nil || p.Outcome != ai.ProbeFailed || !strings.Contains(p.Error, "maximum context length is 8192") {
		t.Errorf("probe = %+v, %v", p, err)
	}
}

func TestStructuredOutputFallsBackToALowerTier(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		switch {
		case bytes.Contains(b, []byte(`"json_schema"`)):
			w.WriteHeader(400)
			_, _ = io.WriteString(w, `{"error":{"message":"response_format json_schema is not supported","type":"invalid_request_error"}}`)
		case bytes.Contains(b, []byte(`"json_object"`)):
			_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"content":"{\"city\":\"Paris\",\"country\":\"France\",\"population_millions\":2}"}}]}`)
		default:
			_, _ = io.WriteString(w, `{"choices":[{"finish_reason":"stop","message":{"content":"731902"}}]}`)
		}
	}))
	defer srv.Close()
	c, _ := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Old"), Preset: "openai-compatible", BaseURL: ptr(srv.URL)})
	m := e.model(c.ID, "old", ai.RoleChat)
	p, err := e.svc.Probe(ctx, m.ID, ai.RoleChat)
	if err != nil || p.Outcome != ai.ProbePassed || *p.Measured.Chat.StructuredOutput != catalog.TierJSONObject {
		t.Errorf("probe = %+v, %v", p, err)
	}
}

func TestRerankProbeNeedsSeparation(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	flat := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Documents []string `json:"documents"`
		}
		_ = json.NewDecoder(r.Body).Decode(&req)
		var results []string
		for i := range req.Documents {
			score := 0.5
			if strings.HasPrefix(req.Documents[i], "Paris") {
				score = 0.6
			}
			results = append(results, fmt.Sprintf(`{"index":%d,"relevance_score":%v}`, i, score))
		}
		_, _ = io.WriteString(w, `{"results":[`+strings.Join(results, ",")+`]}`)
	}))
	defer flat.Close()
	c, _ := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Flat"), Preset: "rerank-http", BaseURL: ptr(flat.URL)})
	m, err := e.svc.CreateModel(ctx, ai.ModelInput{ConnectionID: c.ID, Name: "flat", Roles: []ai.Role{ai.RoleRerank}})
	if err != nil {
		t.Fatal(err)
	}
	p, _ := e.svc.Probe(ctx, m.ID, ai.RoleRerank)
	if p.Outcome != ai.ProbeFailed || !p.Checks[0].OK || p.Checks[1].Name != "separates" || p.Checks[1].OK {
		t.Errorf("probe = %+v", p)
	}
}

func TestASRProbeNeedsFourOfSixWords(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	deaf := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"text":"The weather is nice."}`)
	}))
	defer deaf.Close()
	c, _ := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Deaf"), Preset: "openai-compatible", BaseURL: ptr(deaf.URL)})
	m := e.model(c.ID, "deaf", ai.RoleASR)
	if p, _ := e.svc.Probe(ctx, m.ID, ai.RoleASR); p.Outcome != ai.ProbeFailed || !strings.Contains(p.Checks[0].Detail, "The weather is nice.") {
		t.Errorf("probe = %+v", p)
	}
}

func TestProbeErrors(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	m := e.model(c.ID, fakeai.ChatModel, ai.RoleChat)
	_, err := e.svc.Probe(ctx, m.ID, ai.RoleEmbed)
	wantAppErr(t, err, apperr.Invalid, "role_not_served")
	_, err = e.svc.Probe(ctx, uuid.Must(uuid.NewV7()), ai.RoleChat)
	wantAppErr(t, err, apperr.NotFound, "not_found")
	e.refuse.Store(true)
	p, err := e.svc.Probe(ctx, m.ID, ai.RoleChat)
	if err != nil || p.Outcome != ai.ProbeError || p.Error == "" {
		t.Errorf("unreachable provider: %+v, %v", p, err)
	}
}

func TestProbeUnderDenyDoesNotDial(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.res.Set("api.example.test", "203.0.113.5")
	c, err := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Cloud"), Preset: "openai-compatible",
		BaseURL: ptr("http://api.example.test/v1"), ConfirmExternal: true, Budgets: allBudgets(ai.BudgetUnlimited)})
	if err != nil {
		t.Fatal(err)
	}
	m := e.model(c.ID, fakeai.ChatModel, ai.RoleChat)
	denied := e.start(ai.Config{External: "deny", HealthInterval: time.Hour})
	dials := e.dials.Load()
	p, err := denied.Probe(ctx, m.ID, ai.RoleChat)
	if err != nil || p.Outcome != ai.ProbeError || !strings.Contains(p.Error, "SFM_AI_EXTERNAL") || e.dials.Load() != dials {
		t.Errorf("probe = %+v, %v, %d dials", p, err, e.dials.Load()-dials)
	}
}

// The probe layer is what the latest passed test of each role measured; a test never marks the
// model or the connection as failing.
func TestALaterFailedProbeDropsItsMeasurementAndMarksNothing(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	m := e.model(c.ID, fakeai.ChatModel, ai.RoleChat)
	if p, err := e.svc.Probe(ctx, m.ID, ai.RoleChat); err != nil || p.Outcome != ai.ProbePassed {
		t.Fatalf("first probe = %+v, %v", p, err)
	}
	if got, _ := e.svc.Model(m.ID); got.Sources["chat.context_tokens"] != catalog.SourceProbe {
		t.Fatalf("sources after a pass = %v", got.Sources)
	}
	e.fake.Down(ai.RoleChat, true)
	if p, err := e.svc.Probe(ctx, m.ID, ai.RoleChat); err != nil || p.Outcome != ai.ProbeError {
		t.Fatalf("probe of a model that is down = %+v, %v", p, err)
	}
	got, _ := e.svc.Model(m.ID)
	if _, ok := got.Sources["chat.context_tokens"]; ok || got.Failing {
		t.Errorf("after a failed probe: sources %v, failing %v", got.Sources, got.Failing)
	}
	if conn, _ := e.svc.Connection(c.ID); conn.Health == ai.HealthDown {
		t.Errorf("a probe marked the connection down: %+v", conn)
	}
}

// --- final review fixes -----------------------------------------------------------------------------

// A capability test whose caller gave up stores nothing: the role stays pending, and the health
// checker tests it.
func TestACancelledProbeStoresNothing(t *testing.T) {
	e := newEnv(t)
	c := e.fakeConn("Fake")
	m := e.model(c.ID, fakeai.ChatModel, ai.RoleChat)
	ai.BindForTest(t, e.svc, ai.RoleChat, m.ID)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := e.svc.Probe(ctx, m.ID, ai.RoleChat); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v", err)
	}
	if got, _ := e.svc.Model(m.ID); len(got.Probes) != 0 || e.svc.Status(ai.RoleChat).Reason != ai.ReasonProbePending {
		t.Errorf("probes = %+v, status %+v", got.Probes, e.svc.Status(ai.RoleChat))
	}
	tick(t, e.svc)
	if !e.svc.Status(ai.RoleChat).Available {
		t.Errorf("after the health check: %+v", e.svc.Status(ai.RoleChat))
	}
}

// Bind's test is the administrator's: it finishes and is kept even when the request ends, so the
// next Bind takes it instead of starting over.
func TestBindKeepsTheTestOfAnEndedRequest(t *testing.T) {
	e := newEnv(t)
	ctx, cancel := context.WithCancel(context.Background())
	svc := e.withProtocols(&cancelOnFirstChat{Protocols: adapters.New(), cancel: cancel})
	c, err := svc.CreateConnection(context.Background(), ai.ConnectionInput{Name: ptr("Fake"), Preset: "openai-compatible", BaseURL: ptr(e.fake.URL())})
	if err != nil {
		t.Fatal(err)
	}
	m, err := svc.CreateModel(context.Background(), ai.ModelInput{ConnectionID: c.ID, Name: fakeai.ChatModel, Roles: []ai.Role{ai.RoleChat}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Bind(ctx, ai.RoleChat, ai.BindInput{ModelID: m.ID}); err == nil {
		t.Fatal("a request that ended during the test must not bind")
	}
	e.svc = svc
	first, _ := e.svc.Model(m.ID)
	if len(first.Probes) != 1 || first.Probes[0].Outcome != ai.ProbePassed {
		t.Fatalf("probes = %+v", first.Probes)
	}
	if _, err := e.svc.Bind(context.Background(), ai.RoleChat, ai.BindInput{ModelID: m.ID}); err != nil {
		t.Fatal(err)
	}
	if again, _ := e.svc.Model(m.ID); again.Probes[0].ID != first.Probes[0].ID {
		t.Error("the kept test must be taken, not run again")
	}
}

// A test that could not run (the model answered 503 while loading) is run again by the health
// checker five minutes later; one that ran and failed is not.
func TestAProbeThatCouldNotRunIsTriedAgain(t *testing.T) {
	e := newEnv(t)
	var clock atomic.Int64
	clock.Store(time.Now().UnixNano())
	d := e.deps
	d.Now = func() time.Time { return time.Unix(0, clock.Load()) }
	s, err := ai.New(e.cfg, d)
	if err != nil {
		t.Fatal(err)
	}
	ai.SetRetryBaseForTest(s, time.Millisecond)
	c, err := s.CreateConnection(context.Background(), ai.ConnectionInput{Name: ptr("Fake"), Preset: "openai-compatible", BaseURL: ptr(e.fake.URL())})
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.CreateModel(context.Background(), ai.ModelInput{ConnectionID: c.ID, Name: fakeai.ChatModel, Roles: []ai.Role{ai.RoleChat}})
	if err != nil {
		t.Fatal(err)
	}
	ai.BindForTest(t, s, ai.RoleChat, m.ID)
	e.fake.Down(ai.RoleChat, true)
	tick(t, s)
	if got, _ := s.Model(m.ID); len(got.Probes) != 1 || got.Probes[0].Outcome != ai.ProbeError || s.Status(ai.RoleChat).Reason != ai.ReasonProbeFailed {
		t.Fatalf("while the model answers 503: %+v, %+v", got.Probes, s.Status(ai.RoleChat))
	}
	e.fake.Down(ai.RoleChat, false)
	tick(t, s)
	if s.Status(ai.RoleChat).Available {
		t.Error("a test that could not run is tried again only after five minutes")
	}
	clock.Add(int64(6 * time.Minute))
	tick(t, s)
	if !s.Status(ai.RoleChat).Available {
		t.Errorf("five minutes later: %+v", s.Status(ai.RoleChat))
	}
}

// The probe layer is rebuilt from every role's latest passed test as stored, so a test of one role
// keeps what another process just measured for another role of the same model.
func TestAProbeKeepsWhatAnotherRoleMeasured(t *testing.T) {
	e := newEnv(t)
	c := e.fakeConn("Fake")
	m := e.model(c.ID, fakeai.ChatModel, ai.RoleChat, ai.RoleVision)
	ai.InsertProbeWithoutReloadForTest(t, e.svc, m.ID, ai.RoleVision, catalog.Profile{Chat: &catalog.ChatProfile{Images: ptr(true)}})
	if _, err := e.svc.Probe(context.Background(), m.ID, ai.RoleChat); err != nil {
		t.Fatal(err)
	}
	got, _ := e.svc.Model(m.ID)
	if got.Profile.Chat == nil || got.Profile.Chat.Images == nil || !*got.Profile.Chat.Images || got.Sources["chat.images"] != catalog.SourceProbe {
		t.Errorf("profile = %+v, sources %v", got.Profile.Chat, got.Sources)
	}
}

// cancelOnFirstChat ends the caller's request when the first chat request goes out.
type cancelOnFirstChat struct {
	ai.Protocols
	cancel func()
	once   sync.Once
}

func (c *cancelOnFirstChat) Chat(adapter string, ep ai.Endpoint) (ai.ChatProtocol, error) {
	p, err := c.Protocols.Chat(adapter, ep)
	if err != nil {
		return nil, err
	}
	return chatThatCancels{inner: p, c: c}, nil
}

type chatThatCancels struct {
	inner ai.ChatProtocol
	c     *cancelOnFirstChat
}

func (ch chatThatCancels) Chat(ctx context.Context, call ai.ChatCall) (ai.ChatResult, error) {
	ch.c.once.Do(ch.c.cancel)
	return ch.inner.Chat(ctx, call)
}

func (ch chatThatCancels) ChatStream(ctx context.Context, call ai.ChatCall, onDelta func(string)) (ai.ChatResult, error) {
	ch.c.once.Do(ch.c.cancel)
	return ch.inner.ChatStream(ctx, call, onDelta)
}
