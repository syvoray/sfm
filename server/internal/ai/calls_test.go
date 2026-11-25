// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/adapters"
	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/ai/netguard"
	"github.com/syvoray/sfm/server/internal/fakeai"
	"github.com/syvoray/sfm/server/internal/store/db"
)

func TestChatUsesPerUseSettings(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	rec := &recorder{Protocols: adapters.New()}
	svc := e.withProtocols(rec)
	c := e.fakeConn("Fake")
	e.readyWith(ai.RoleChat, c.ID, fakeai.ChatModel, &catalog.Profile{Chat: &catalog.ChatProfile{Reasoning: map[string]map[string]any{
		"off": {"chat_template_kwargs": map[string]any{"enable_thinking": false}},
		"low": {"chat_template_kwargs": map[string]any{"enable_thinking": true}}}}})
	ai.ReloadForTest(t, svc)
	res, err := svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{System: "Summarise.", Messages: userText("Hello")})
	if err != nil || res.Text != "Hello" || res.Model != fakeai.ChatModel || res.Usage.InputTokens == 0 {
		t.Fatalf("res = %+v, %v", res, err)
	}
	call := rec.lastChat()
	if call.Model != fakeai.ChatModel || call.System != "Summarise." || call.MaxTokens != 2048 || call.Temperature == nil || *call.Temperature != 0.2 ||
		!reflect.DeepEqual(call.Extra, map[string]any{"chat_template_kwargs": map[string]any{"enable_thinking": false}}) {
		t.Errorf("analyze call = %+v", call)
	}
	if _, err := svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Use: ai.UseAsk, Messages: userText("Q")}); err != nil {
		t.Fatal(err)
	}
	if call := rec.lastChat(); call.MaxTokens != 1024 || *call.Temperature != 0.3 ||
		!reflect.DeepEqual(call.Extra, map[string]any{"chat_template_kwargs": map[string]any{"enable_thinking": true}}) {
		t.Errorf("ask call = %+v", call)
	}
	if _, err := svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Use: ai.UseDescribeImage, Messages: userText("x")}); err == nil {
		t.Error("a vision use on the chat role must fail")
	}
}

func TestTemperatureIsNotSentWhenTheModelRefusesIt(t *testing.T) {
	e := newEnv(t)
	rec := &recorder{Protocols: adapters.New()}
	svc := e.withProtocols(rec)
	c := e.fakeConn("Fake")
	e.readyWith(ai.RoleChat, c.ID, fakeai.ChatModel, &catalog.Profile{Chat: &catalog.ChatProfile{Temperature: ptr(false)}})
	ai.ReloadForTest(t, svc)
	if _, err := svc.Chat(context.Background(), ai.RoleChat, ai.ChatRequest{Messages: userText("x")}); err != nil {
		t.Fatal(err)
	}
	if rec.lastChat().Temperature != nil {
		t.Error("temperature sent to a model whose profile refuses it")
	}
}

func TestChatCapsOutputToTheContextWindow(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	rec := &recorder{Protocols: adapters.New()}
	svc := e.withProtocols(rec)
	c := e.fakeConn("Fake")
	e.readyWith(ai.RoleChat, c.ID, fakeai.ChatModel, &catalog.Profile{Chat: &catalog.ChatProfile{ContextTokens: ptr(4096), MaxOutputTokens: ptr(1500)}})
	ai.ReloadForTest(t, svc)
	if _, err := svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: userText("hi")}); err != nil {
		t.Fatal(err)
	}
	if got := rec.lastChat().MaxTokens; got != 1500 {
		t.Errorf("short prompt: max tokens = %d, want the model's 1500", got)
	}
	req := ai.ChatRequest{System: "S", Messages: userText(strings.Repeat("abc ", 2400))}
	if got := ai.EstimatePrompt(req); got != 3217 {
		t.Fatalf("EstimatePrompt = %d, want 8 + 1 + 8 + 3200", got)
	}
	if _, err := svc.Chat(ctx, ai.RoleChat, req); err != nil {
		t.Fatal(err)
	}
	if got := rec.lastChat().MaxTokens; got != 4096-3217 {
		t.Errorf("long prompt: max tokens = %d, want %d", got, 4096-3217)
	}
	before, _ := rec.count()
	_, err := svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: userText(strings.Repeat("abc ", 3050))})
	if !errors.Is(err, ai.ErrPromptTooLong) {
		t.Errorf("err = %v, want ErrPromptTooLong", err)
	}
	if after, _ := rec.count(); after != before {
		t.Error("a prompt that fills the window must not be sent")
	}
	if got := ai.EstimatePrompt(ai.ChatRequest{Messages: []ai.Message{{Role: "user", Parts: []ai.Part{{ImageJPEG: []byte{1}}, {AudioWAV: makeWAV(2.5)}}}}}); got != 8+8+1600+96 {
		t.Errorf("image and audio estimate = %d", got)
	}
}

func TestChatJSONValidatesAndGivesUpAfterTwoRepairs(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	rec := &recorder{Protocols: adapters.New()}
	svc := e.withProtocols(rec)
	c := e.fakeConn("Fake")
	e.ready(ai.RoleChat, c.ID, fakeai.ChatModel)
	ai.ReloadForTest(t, svc)
	schema := json.RawMessage(`{"type":"object","additionalProperties":false,"required":["name","age"],"properties":{"name":{"type":"string","minLength":1},"age":{"type":"integer","minimum":0}}}`)
	res, err := svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: userText("Ana, 30"), Schema: schema})
	if err != nil || string(res.JSON) != `{"age":0,"name":"x"}` || res.Text != string(res.JSON) {
		t.Fatalf("res = %+v, %v", res, err)
	}
	if call := rec.lastChat(); call.Output != catalog.TierJSONSchema {
		t.Errorf("tier = %q", call.Output)
	}
	e.fake.Script("bad", "not json at all")
	before, _ := rec.count()
	_, err = svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: userText("FAKE:bad"), Schema: schema, Background: true})
	if !errors.Is(err, ai.ErrInvalidOutput) {
		t.Errorf("err = %v, want ErrInvalidOutput", err)
	}
	if after, _ := rec.count(); after-before != 3 {
		t.Errorf("calls = %d, want 1 + 2 repairs", after-before)
	}
	if _, ok := ai.ParkReason(ai.RoleChat, err); ok {
		t.Error("invalid output is a job failure, not a reason to park")
	}
}

func TestChatStreamDeliversOnlyAnswerText(t *testing.T) {
	e := newEnv(t)
	c := e.fakeConn("Fake")
	e.ready(ai.RoleChat, c.ID, fakeai.ChatModel)
	e.fake.Script("think", "<think>Let me plan.</think>The answer is 4.")
	var deltas []string
	res, err := e.svc.ChatStream(context.Background(), ai.RoleChat, ai.ChatRequest{Use: ai.UseAsk, Messages: userText("FAKE:think")},
		func(d string) { deltas = append(deltas, d) })
	joined := strings.Join(deltas, "")
	if err != nil || joined != "The answer is 4." || res.Text != "The answer is 4." || len(deltas) < 2 {
		t.Errorf("deltas %q, res %+v, %v", deltas, res, err)
	}
	if _, err := e.svc.ChatStream(context.Background(), ai.RoleChat, ai.ChatRequest{Messages: userText("x"), Schema: json.RawMessage(`{}`)}, func(string) {}); err == nil {
		t.Error("ChatStream with a schema must fail")
	}
}

func TestChatStreamCallsOnDeltaSequentiallyAndNeverAfterReturning(t *testing.T) {
	e := newEnv(t)
	rec := &recorder{Protocols: adapters.New()}
	svc := e.withProtocols(rec)
	c := e.fakeConn("Fake")
	e.ready(ai.RoleChat, c.ID, fakeai.ChatModel)
	ai.ReloadForTest(t, svc)
	rec.stream = func(ctx context.Context, onDelta func(string)) (ai.ChatResult, error) {
		var wg sync.WaitGroup
		for i := 0; i < 8; i++ {
			wg.Add(1)
			go func() { defer wg.Done(); onDelta("x") }()
		}
		wg.Wait()
		go func() { time.Sleep(50 * time.Millisecond); onDelta("late") }()
		return ai.ChatResult{Text: "xxxxxxxx", FinishReason: ai.FinishStop}, nil
	}
	var inside, overlap, late atomic.Int32
	var returned atomic.Bool
	_, err := svc.ChatStream(context.Background(), ai.RoleChat, ai.ChatRequest{Messages: userText("x")}, func(string) {
		if returned.Load() {
			late.Add(1)
		}
		if inside.Add(1) > 1 {
			overlap.Add(1)
		}
		time.Sleep(time.Millisecond)
		inside.Add(-1)
	})
	returned.Store(true)
	time.Sleep(100 * time.Millisecond)
	if err != nil || overlap.Load() != 0 || late.Load() != 0 {
		t.Errorf("err %v, overlapping calls %d, calls after return %d", err, overlap.Load(), late.Load())
	}
}

func TestChatStreamRetriesOnlyBeforeTheFirstDelta(t *testing.T) {
	e := newEnv(t)
	rec := &recorder{Protocols: adapters.New()}
	svc := e.withProtocols(rec)
	c := e.fakeConn("Fake")
	e.ready(ai.RoleChat, c.ID, fakeai.ChatModel)
	ai.ReloadForTest(t, svc)
	calls := 0
	rec.stream = func(ctx context.Context, onDelta func(string)) (ai.ChatResult, error) {
		calls++
		if calls == 1 {
			return ai.ChatResult{}, &ai.ProviderError{Status: 503}
		}
		onDelta("ok")
		return ai.ChatResult{Text: "ok", FinishReason: ai.FinishStop}, nil
	}
	if res, err := svc.ChatStream(context.Background(), ai.RoleChat, ai.ChatRequest{Messages: userText("x")}, func(string) {}); err != nil || res.Text != "ok" || calls != 2 {
		t.Errorf("before the first delta: %+v, %v, %d calls", res, err, calls)
	}
	calls = 0
	rec.stream = func(ctx context.Context, onDelta func(string)) (ai.ChatResult, error) {
		calls++
		onDelta("partial ")
		return ai.ChatResult{}, &ai.ProviderError{Status: 503}
	}
	if _, err := svc.ChatStream(context.Background(), ai.RoleChat, ai.ChatRequest{Messages: userText("x")}, func(string) {}); !errors.Is(err, ai.ErrUnavailable) || calls != 1 {
		t.Errorf("after the first delta: %v, %d calls", err, calls)
	}
}

func TestCallFailureMarksConnectionDown(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.res.Set("gpu.lan", "10.0.0.5")
	lan, err := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Lan"), Preset: "openai-compatible", BaseURL: ptr("http://gpu.lan:8000/v1")})
	if err != nil {
		t.Fatal(err)
	}
	e.ready(ai.RoleChat, lan.ID, fakeai.ChatModel)
	n := len(e.hub.Events())
	e.refuse.Store(true)
	_, err = e.svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: userText("hi"), Background: true})
	if !errors.Is(err, ai.ErrUnavailable) {
		t.Fatalf("err = %v, want ErrUnavailable", err)
	}
	if r, ok := ai.ParkReason(ai.RoleChat, err); !ok || r != "model:chat" {
		t.Errorf("park reason = %q, %v", r, ok)
	}
	if s := e.svc.Status(ai.RoleChat); s.Reason != ai.ReasonConnectionDown {
		t.Errorf("status = %+v", s)
	}
	if len(e.hub.Events()) != n+1 {
		t.Error("the process that saw the failure must publish it")
	}
	dials := e.dials.Load()
	if _, err := e.svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: userText("hi")}); !errors.Is(err, ai.ErrUnavailable) || e.dials.Load() != dials {
		t.Errorf("a role that is down must fail without dialing: %v, %d new dials", err, e.dials.Load()-dials)
	}
}

func TestProviderErrorsMarkTheModelFailing(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	e.ready(ai.RoleChat, c.ID, fakeai.ChatModel)
	e.ready(ai.RoleEmbed, c.ID, fakeai.EmbedModel)
	e.fake.Down(ai.RoleChat, true)
	if _, err := e.svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: userText("hi")}); !errors.Is(err, ai.ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
	if s := e.svc.Status(ai.RoleChat); s.Reason != ai.ReasonModelFailing {
		t.Errorf("chat = %+v", s)
	}
	em, _ := e.svc.EmbedModel(ctx)
	if _, err := e.svc.Embed(ctx, em.ID, ai.EmbedQuery, []string{"x"}, false); err != nil || !e.svc.Status(ai.RoleEmbed).Available {
		t.Errorf("another model of the same connection must keep working: %v", err)
	}
}

func TestBudgetBlocksBackgroundCallsOnly(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	if _, err := e.svc.UpdateConnection(ctx, c.ID, ai.ConnectionInput{Budgets: ai.Budgets{ai.RoleChat: {Mode: ai.BudgetUnits, Limit: 1}}}); err != nil {
		t.Fatal(err)
	}
	e.ready(ai.RoleChat, c.ID, fakeai.ChatModel)
	bg := ai.ChatRequest{Messages: userText("hello"), Background: true}
	if _, err := e.svc.Chat(ctx, ai.RoleChat, bg); err != nil {
		t.Fatalf("first background call: %v", err)
	}
	_, err := e.svc.Chat(ctx, ai.RoleChat, bg)
	if !errors.Is(err, ai.ErrBudget) {
		t.Fatalf("err = %v, want ErrBudget", err)
	}
	if r, ok := ai.ParkReason(ai.RoleChat, err); !ok || r != "budget:chat" {
		t.Errorf("park reason = %q", r)
	}
	if _, err := e.svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: userText("hello")}); err != nil {
		t.Errorf("interactive calls ignore the budget: %v", err)
	}
	if !e.svc.Status(ai.RoleChat).Available {
		t.Error("an exhausted budget does not make the role unavailable")
	}
	day := pgtype.Date{Time: time.Now().UTC().Truncate(24 * time.Hour), Valid: true}
	rows, _ := e.st.Queries().ListAIUsage(ctx, db.ListAIUsageParams{FromDay: day, ToDay: day})
	var bgReq, fgReq int64
	for _, r := range rows {
		if r.Background {
			bgReq += r.Requests
		} else {
			fgReq += r.Requests
		}
	}
	if bgReq != 1 || fgReq != 1 {
		t.Errorf("metered requests: background %d, interactive %d", bgReq, fgReq)
	}
}

func TestRerankReturnsScoresAndTheCalibratedCutoff(t *testing.T) {
	e := newEnv(t)
	c := e.fakeConn("Fake")
	e.readyWith(ai.RoleRerank, c.ID, fakeai.RerankModel, &catalog.Profile{Rerank: &catalog.RerankProfile{Cutoff: ptr(0.2), MaxDocs: ptr(2)}})
	res, err := e.svc.Rerank(context.Background(), "capital of France",
		[]string{"Bananas are rich in potassium.", "Paris is the capital of France.", "Capital letters."})
	if err != nil || !slices.Equal(res.Scores, []float64{0, 1, 1.0 / 3}) || res.Cutoff != 0.2 {
		t.Errorf("res = %+v, %v", res, err)
	}
	if l, ok := e.svc.Limits(ai.RoleRerank); !ok || l.RerankMaxDocs != 2 {
		t.Errorf("limits = %+v", l)
	}
}

func TestTranscribeChecksTheClip(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	e.ready(ai.RoleASR, c.ID, fakeai.ASRModel)
	dir := t.TempDir()
	write := func(name string, b []byte) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	clip := makeWAV(2)
	sum := sha256.Sum256(clip)
	e.fake.ScriptAudio(hex.EncodeToString(sum[:]), "olá mundo")
	text, lang, err := e.svc.Transcribe(ctx, write("a.wav", clip), "pt", true)
	if err != nil || text != "olá mundo" || lang != "pt" {
		t.Errorf("transcribe = %q, %q, %v", text, lang, err)
	}
	if _, _, err := e.svc.Transcribe(ctx, write("long.wav", makeWAV(31)), "", true); err == nil || errors.Is(err, ai.ErrUnavailable) {
		t.Errorf("a clip longer than 30 s: %v", err)
	}
	if _, _, err := e.svc.Transcribe(ctx, write("x.wav", []byte("not audio")), "", true); err == nil {
		t.Error("not a WAV file must fail")
	}
	day := pgtype.Date{Time: time.Now().UTC().Truncate(24 * time.Hour), Valid: true}
	rows, _ := e.st.Queries().ListAIUsage(ctx, db.ListAIUsageParams{FromDay: day, ToDay: day})
	if len(rows) != 1 || rows[0].AudioSeconds != 2 || rows[0].Requests != 1 {
		t.Errorf("usage = %+v", rows)
	}
}

func TestLimitsReflectTheProfile(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	if _, ok := e.svc.Limits(ai.RoleChat); ok {
		t.Error("an unbound role has no limits")
	}
	e.readyWith(ai.RoleChat, c.ID, fakeai.ChatModel, &catalog.Profile{Chat: &catalog.ChatProfile{
		ContextTokens: ptr(32768), MaxOutputTokens: ptr(4096), MaxImages: ptr(4), MaxImageEdge: ptr(1568)}})
	e.ready(ai.RoleASR, c.ID, fakeai.ASRModel)
	chat, _ := e.svc.Limits(ai.RoleChat)
	if chat != (ai.Limits{ContextTokens: 32768, MaxOutputTokens: 4096, MaxImages: 4, MaxImageEdge: 1568}) {
		t.Errorf("chat = %+v", chat)
	}
	if l, _ := e.svc.Limits(ai.RoleASR); l != (ai.Limits{ASRMaxClipSeconds: 30}) {
		t.Errorf("asr = %+v", l)
	}
	// Search takes RerankMaxDocs as its candidate count: 30 through rerank-llm unless the profile says less.
	for _, tc := range []struct {
		name    string
		adapter string
		maxDocs *int
		want    int
	}{
		{"rerank-llm", catalog.AdapterRerankLLM, nil, 30},
		{"rerank-llm-50", catalog.AdapterRerankLLM, ptr(50), 30},
		{"rerank-llm-10", catalog.AdapterRerankLLM, ptr(10), 10},
		{"rerank-http", catalog.AdapterRerankHTTP, nil, 64},
		{"rerank-http-100", catalog.AdapterRerankHTTP, ptr(100), 100},
	} {
		in := ai.ModelInput{ConnectionID: c.ID, Name: tc.name, Roles: []ai.Role{ai.RoleRerank},
			Adapters: map[ai.Role]string{ai.RoleRerank: tc.adapter}}
		if tc.maxDocs != nil {
			in.Manual = &catalog.Profile{Rerank: &catalog.RerankProfile{MaxDocs: tc.maxDocs}}
		}
		m, err := e.svc.CreateModel(ctx, in)
		if err != nil {
			t.Fatal(err)
		}
		ai.BindForTest(t, e.svc, ai.RoleRerank, m.ID)
		if l, _ := e.svc.Limits(ai.RoleRerank); l != (ai.Limits{RerankMaxDocs: tc.want}) {
			t.Errorf("%s: limits = %+v, want RerankMaxDocs %d", tc.name, l, tc.want)
		}
	}
}

func TestMetricsAreCollected(t *testing.T) {
	e := newEnv(t)
	reg := prometheus.NewRegistry()
	reg.MustRegister(e.svc.Collectors()...)
	c := e.fakeConn("Fake")
	e.ready(ai.RoleChat, c.ID, fakeai.ChatModel)
	if _, err := e.svc.Chat(context.Background(), ai.RoleChat, ai.ChatRequest{Messages: userText("hello")}); err != nil {
		t.Fatal(err)
	}
	want := `
# HELP sfm_ai_requests_total AI calls by role, connection and outcome.
# TYPE sfm_ai_requests_total counter
sfm_ai_requests_total{connection="Fake",outcome="ok",role="chat"} 1
# HELP sfm_ai_role_available Whether each AI role is available (1) or not (0).
# TYPE sfm_ai_role_available gauge
sfm_ai_role_available{role="asr"} 0
sfm_ai_role_available{role="chat"} 1
sfm_ai_role_available{role="embed"} 0
sfm_ai_role_available{role="rerank"} 0
sfm_ai_role_available{role="vision"} 0
`
	if err := testutil.GatherAndCompare(reg, strings.NewReader(want), "sfm_ai_requests_total", "sfm_ai_role_available"); err != nil {
		t.Error(err)
	}
	if n, _ := testutil.GatherAndCount(reg, "sfm_ai_tokens_total"); n != 2 {
		t.Errorf("token series = %d, want input and output", n)
	}
}

// statusServer is an OpenAI-compatible endpoint whose chat route answers status with body.
func statusServer(t *testing.T, status int, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/models" {
			_, _ = io.WriteString(w, `{"data":[{"id":"m"}]}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return srv.URL + "/v1"
}

func TestAnAuthenticationFailureMarksTheConnectionDown(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c, err := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Keyed"), Preset: "openai-compatible",
		BaseURL: ptr(statusServer(t, 401, `{"error":{"message":"Invalid API key","code":"invalid_api_key"}}`))})
	if err != nil {
		t.Fatal(err)
	}
	e.ready(ai.RoleChat, c.ID, "m")
	_, err = e.svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: userText("hi")})
	if !errors.Is(err, ai.ErrUnavailable) || e.svc.Status(ai.RoleChat).Reason != ai.ReasonConnectionDown {
		t.Errorf("err = %v, status %+v", err, e.svc.Status(ai.RoleChat))
	}
	if got, _ := e.svc.Connection(c.ID); !strings.Contains(got.HealthError, "401") || strings.Contains(got.HealthError, "hi") {
		t.Errorf("health error = %q", got.HealthError)
	}
}

func TestABadRequestIsTheCallersProblem(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c, err := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Strict"), Preset: "openai-compatible",
		BaseURL: ptr(statusServer(t, 400, `{"error":{"message":"unsupported parameter","type":"invalid_request_error"}}`))})
	if err != nil {
		t.Fatal(err)
	}
	e.ready(ai.RoleChat, c.ID, "m")
	_, err = e.svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: userText("hi"), Background: true})
	var pe *ai.ProviderError
	if !errors.As(err, &pe) || pe.Status != 400 || errors.Is(err, ai.ErrUnavailable) || !e.svc.Status(ai.RoleChat).Available {
		t.Errorf("err = %v, status %+v", err, e.svc.Status(ai.RoleChat))
	}
}

// A local name that starts to resolve outside the local network is refused before any packet leaves
// and the connection must be confirmed as external.
func TestANameThatNowResolvesOutsideNeedsConfirmation(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.res.Set("gpu.lan", "10.0.0.5")
	c, err := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Lan"), Preset: "openai-compatible", BaseURL: ptr("http://gpu.lan:8000/v1")})
	if err != nil {
		t.Fatal(err)
	}
	e.ready(ai.RoleChat, c.ID, fakeai.ChatModel)
	e.res.Set("gpu.lan", "203.0.113.9")
	dials := e.dials.Load()
	_, err = e.svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: userText("hi")})
	if !errors.Is(err, ai.ErrUnavailable) || e.dials.Load() != dials {
		t.Errorf("err = %v, %d dials", err, e.dials.Load()-dials)
	}
	if got, _ := e.svc.Connection(c.ID); got.Locality != netguard.External || got.ExternalConfirmed ||
		e.svc.Status(ai.RoleChat).Reason != ai.ReasonNeedsConfirmation {
		t.Errorf("connection = %+v, status %+v", got, e.svc.Status(ai.RoleChat))
	}
}

func TestEmbedRefusesVectorsShorterThanConfigured(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"data":[{"index":0,"embedding":[1,0]}]}`)
	}))
	defer srv.Close()
	c, err := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Small"), Preset: "openai-compatible", BaseURL: ptr(srv.URL + "/v1")})
	if err != nil {
		t.Fatal(err)
	}
	m := e.readyWith(ai.RoleEmbed, c.ID, "tiny", &catalog.Profile{Embed: &catalog.EmbedProfile{Dimension: ptr(4)}})
	if _, err := e.svc.Embed(ctx, m.ID, ai.EmbedDocument, []string{"x"}, true); err == nil || !strings.Contains(err.Error(), "dimensions") {
		t.Errorf("err = %v", err)
	}
}

// --- final review fixes -----------------------------------------------------------------------------

// A call that runs out of time waiting for the connection (its rpm, or the pause after a 429) never
// reached the provider: it is unavailable, and the model is not marked failing.
func TestWaitingForTheConnectionIsNotTheModelsFault(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c, err := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Fake"), Preset: "openai-compatible",
		BaseURL: ptr(e.fake.URL()), RequestsPerMinute: ptr(1)})
	if err != nil {
		t.Fatal(err)
	}
	m := e.ready(ai.RoleChat, c.ID, fakeai.ChatModel)
	if _, err := e.svc.Bind(ctx, ai.RoleChat, ai.BindInput{ModelID: m.ID, Uses: map[ai.Use]ai.UseSettings{ai.UseAnalyze: {TimeoutMS: 300}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: userText("one"), Background: true}); err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: userText("two"), Background: true})
	if reason, ok := ai.ParkReason(ai.RoleChat, err); !ok || reason != "model:chat" {
		t.Errorf("err = %v: the job must park", err)
	}
	if got, _ := e.svc.Model(m.ID); got.Failing || !e.svc.Status(ai.RoleChat).Available {
		t.Errorf("the model was marked failing although the provider was never asked: %+v", got)
	}
}

func TestWaitingBehindA429PauseIsNotTheModelsFault(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/chat/completions") && calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, `{"error":{"message":"slow down","type":"rate_limit"}}`)
			return
		}
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`)
	}))
	defer srv.Close()
	c, err := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("RL"), Preset: "openai-compatible", BaseURL: ptr(srv.URL + "/v1")})
	if err != nil {
		t.Fatal(err)
	}
	m := e.ready(ai.RoleChat, c.ID, "chat-model")
	if _, err := e.svc.Bind(ctx, ai.RoleChat, ai.BindInput{ModelID: m.ID,
		Uses: map[ai.Use]ai.UseSettings{ai.UseAnalyze: {TimeoutMS: 500}, ai.UseQuery: {TimeoutMS: 100_000}}}); err != nil {
		t.Fatal(err)
	}
	qctx, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	_, _ = e.svc.Chat(qctx, ai.RoleChat, ai.ChatRequest{Use: ai.UseQuery, Messages: userText("q")}) // the 429 pauses the gate
	_, err = e.svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: userText("bg"), Background: true})
	if !errors.Is(err, ai.ErrUnavailable) {
		t.Errorf("behind the pause: %v", err)
	}
	if got, _ := e.svc.Model(m.ID); got.Failing {
		t.Errorf("a 429 pause made the model failing: %+v", got)
	}
}

// A provider that cannot be reached (its name stopped resolving, or the dial timed out while the call
// still had time) is a transport failure: the connection goes down and the job parks.
func TestUnreachableProviderTakesTheConnectionDown(t *testing.T) {
	t.Run("dns", func(t *testing.T) {
		e := newEnv(t)
		e.res.Set("gpu.lan", "10.0.0.5")
		lan, _ := e.svc.CreateConnection(context.Background(), ai.ConnectionInput{Name: ptr("Lan"), Preset: "openai-compatible", BaseURL: ptr("http://gpu.lan:8000/v1")})
		e.ready(ai.RoleChat, lan.ID, fakeai.ChatModel)
		e.res.Forget("gpu.lan")
		_, err := e.svc.Chat(context.Background(), ai.RoleChat, ai.ChatRequest{Messages: userText("hi"), Background: true})
		if reason, ok := ai.ParkReason(ai.RoleChat, err); !ok || reason != "model:chat" {
			t.Errorf("err = %v: the job must park", err)
		}
		if got, _ := e.svc.Connection(lan.ID); got.Health != ai.HealthDown {
			t.Errorf("connection = %+v", got)
		}
	})
	t.Run("dial timeout", func(t *testing.T) {
		e := newEnv(t)
		d := e.deps
		d.Dial = func(ctx context.Context, network, address string) (net.Conn, error) {
			if strings.HasPrefix(address, "127.0.0.1:") {
				return (&net.Dialer{}).DialContext(ctx, network, address)
			}
			return (&net.Dialer{Timeout: 100 * time.Millisecond}).DialContext(ctx, network, "192.0.2.1:9") // TEST-NET-1: never answers
		}
		svc, err := ai.New(e.cfg, d)
		if err != nil {
			t.Fatal(err)
		}
		ai.SetRetryBaseForTest(svc, time.Millisecond)
		e.res.Set("gpu.lan", "10.0.0.5")
		lan, err := svc.CreateConnection(context.Background(), ai.ConnectionInput{Name: ptr("Lan"), Preset: "openai-compatible", BaseURL: ptr("http://gpu.lan:8000/v1")})
		if err != nil {
			t.Fatal(err)
		}
		m, err := svc.CreateModel(context.Background(), ai.ModelInput{ConnectionID: lan.ID, Name: fakeai.ChatModel, Roles: []ai.Role{ai.RoleChat}})
		if err != nil {
			t.Fatal(err)
		}
		ai.BindForTest(t, svc, ai.RoleChat, m.ID)
		ai.ProbeForTest(t, svc, m.ID, ai.RoleChat, ai.ProbePassed)
		_, err = svc.Chat(context.Background(), ai.RoleChat, ai.ChatRequest{Messages: userText("hi"), Background: true})
		if reason, ok := ai.ParkReason(ai.RoleChat, err); !ok || reason != "model:chat" {
			t.Errorf("err = %v: the job must park", err)
		}
		if got, _ := svc.Connection(lan.ID); got.Health != ai.HealthDown {
			t.Errorf("connection = %+v", got)
		}
	})
}

// A provider that reports negative usage is metered as zero: no panic, no refund of the budget.
func TestNegativeUsageIsMeteredAsZero(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":{"prompt_tokens":-5,"completion_tokens":-3,"cost":-0.5}}`)
	}))
	defer srv.Close()
	c, _ := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Odd"), Preset: "openai-compatible", BaseURL: ptr(srv.URL + "/v1")})
	e.ready(ai.RoleChat, c.ID, "odd")
	if _, err := e.svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: userText("hi"), Background: true}); err != nil {
		t.Fatal(err)
	}
	rows, _, err := e.svc.Usage(ctx, time.Now(), time.Now())
	if err != nil || len(rows) != 1 || rows[0].InputTokens != 0 || rows[0].OutputTokens != 0 || rows[0].EstimatedCost != 0 {
		t.Errorf("usage = %+v, %v", rows, err)
	}
}
