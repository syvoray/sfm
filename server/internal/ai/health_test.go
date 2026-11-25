// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/ai/netguard"
	"github.com/syvoray/sfm/server/internal/fakeai"
)

func tick(t *testing.T, s *ai.Service) {
	t.Helper()
	if err := s.CheckHealth(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func countOf(list []string, s string) int {
	n := 0
	for _, x := range list {
		if x == s {
			n++
		}
	}
	return n
}

func TestHealthTickReleasesParkedReasonsEveryTick(t *testing.T) {
	e := newEnv(t)
	c := e.fakeConn("Fake")
	e.ready(ai.RoleChat, c.ID, fakeai.ChatModel)
	e.queue.Reset()
	tick(t, e.svc)
	tick(t, e.svc)
	r := e.queue.Released()
	for _, reason := range []string{"model:chat", "nomodel:chat", "budget:chat"} {
		if countOf(r, reason) != 2 {
			t.Errorf("%s released %d times in two ticks, want 2 (%v)", reason, countOf(r, reason), r)
		}
	}
	if countOf(r, "model:vision") != 0 {
		t.Errorf("a role without a model must stay parked: %v", r)
	}
}

func TestConnectionDownAndBackReleasesTheJobs(t *testing.T) {
	e := newEnv(t)
	e.res.Set("gpu.lan", "10.0.0.5")
	lan, _ := e.svc.CreateConnection(context.Background(), ai.ConnectionInput{Name: ptr("Lan"), Preset: "openai-compatible", BaseURL: ptr("http://gpu.lan:8000/v1")})
	e.ready(ai.RoleChat, lan.ID, fakeai.ChatModel)
	e.refuse.Store(true)
	tick(t, e.svc)
	if s := e.svc.Status(ai.RoleChat); s.Reason != ai.ReasonConnectionDown {
		t.Fatalf("status = %+v", s)
	}
	if got, _ := e.svc.Connection(lan.ID); got.Health != ai.HealthDown || got.HealthError == "" {
		t.Errorf("connection = %+v", got)
	}
	e.queue.Reset()
	e.refuse.Store(false)
	tick(t, e.svc)
	if !e.svc.Status(ai.RoleChat).Available || countOf(e.queue.Released(), "model:chat") == 0 {
		t.Errorf("back up: %+v, released %v", e.svc.Status(ai.RoleChat), e.queue.Released())
	}
}

func TestModelMissingFromListingMakesRoleUnavailable(t *testing.T) {
	e := newEnv(t)
	var listed atomic.Bool
	listed.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if listed.Load() {
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"m1"},{"id":"m2"}]}`)
		} else {
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"m2"}]}`)
		}
	}))
	defer srv.Close()
	c, _ := e.svc.CreateConnection(context.Background(), ai.ConnectionInput{Name: ptr("Runtime"), Preset: "openai-compatible", BaseURL: ptr(srv.URL)})
	e.ready(ai.RoleChat, c.ID, "m1")
	tick(t, e.svc)
	if !e.svc.Status(ai.RoleChat).Available {
		t.Fatalf("listed: %+v", e.svc.Status(ai.RoleChat))
	}
	listed.Store(false)
	tick(t, e.svc)
	if s := e.svc.Status(ai.RoleChat); s.Reason != ai.ReasonModelMissing {
		t.Errorf("gone from the listing: %+v", s)
	}
	if m := e.svc.Models(&c.ID)[0]; !m.Missing {
		t.Errorf("model = %+v", m)
	}
	listed.Store(true)
	tick(t, e.svc)
	if !e.svc.Status(ai.RoleChat).Available {
		t.Errorf("back in the listing: %+v", e.svc.Status(ai.RoleChat))
	}
}

// whisperLike answers like whisper.cpp's server: /health, the transcription route, and no model listing.
func whisperLike(t *testing.T, loading *atomic.Bool) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			if loading.Load() {
				w.WriteHeader(503)
				_, _ = io.WriteString(w, `{"status":"loading model"}`)
				return
			}
			_, _ = io.WriteString(w, `{"status":"ok"}`)
		case "/v1/audio/transcriptions":
			_, _ = io.WriteString(w, `{"text":"The weather is sunny today and the train arrives at noon."}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestHealthPathThatIsNotAListing(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var loading atomic.Bool
	srv := whisperLike(t, &loading)
	w, err := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Whisper"), Preset: "whispercpp", BaseURL: ptr(srv.URL)})
	if err != nil {
		t.Fatal(err)
	}
	m := e.model(w.ID, "ggml-large-v3-turbo", ai.RoleASR)
	if _, err := e.svc.Bind(ctx, ai.RoleASR, ai.BindInput{ModelID: m.ID}); err != nil {
		t.Fatalf("the transcription probe decides: %v", err)
	}
	tick(t, e.svc)
	if s := e.svc.Status(ai.RoleASR); !s.Available {
		t.Errorf("a server without a model listing must stay available: %+v", s)
	}
	loading.Store(true)
	tick(t, e.svc)
	if s := e.svc.Status(ai.RoleASR); s.Reason != ai.ReasonConnectionDown {
		t.Errorf("503 on /health: %+v", s)
	}
	loading.Store(false)

	// The same server through the generic preset: its default health check is the listing, which this
	// server does not have; the connection's options point the check at /health on the host.
	generic, _ := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Generic"), Preset: "openai-compatible", BaseURL: ptr(srv.URL + "/v1")})
	tick(t, e.svc)
	if got, _ := e.svc.Connection(generic.ID); got.Health != ai.HealthDown {
		t.Errorf("without the override = %+v", got)
	}
	if _, err := e.svc.UpdateConnection(ctx, generic.ID, ai.ConnectionInput{Options: json.RawMessage(`{"health":{"path":"/health","root":true,"lists":false}}`)}); err != nil {
		t.Fatal(err)
	}
	tick(t, e.svc)
	if got, _ := e.svc.Connection(generic.ID); got.Health != ai.HealthUp {
		t.Errorf("with the override = %+v", got)
	}
}

func TestFailingModelIsClearedOnlyWhenItAnswersAgain(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	e.ready(ai.RoleChat, c.ID, fakeai.ChatModel)
	e.fake.Down(ai.RoleChat, true)
	if _, err := e.svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: userText("hi")}); !errors.Is(err, ai.ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
	tick(t, e.svc)
	if s := e.svc.Status(ai.RoleChat); s.Reason != ai.ReasonModelFailing {
		t.Errorf("the connection is up but the model still fails: %+v", s)
	}
	e.fake.Down(ai.RoleChat, false)
	e.queue.Reset()
	tick(t, e.svc)
	if !e.svc.Status(ai.RoleChat).Available || countOf(e.queue.Released(), "model:chat") == 0 {
		t.Errorf("answering again: %+v, released %v", e.svc.Status(ai.RoleChat), e.queue.Released())
	}
}

func TestLocalConnectionThatTurnsExternalIsSuspended(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.res.Set("gpu.lan", "10.0.0.5")
	lan, _ := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Lan"), Preset: "openai-compatible", BaseURL: ptr("http://gpu.lan:8000/v1")})
	e.ready(ai.RoleChat, lan.ID, fakeai.ChatModel)
	e.res.Set("gpu.lan", "203.0.113.9")
	dials := e.dials.Load()
	tick(t, e.svc)
	if e.dials.Load() != dials {
		t.Error("a connection that turned external must not be contacted")
	}
	if got, _ := e.svc.Connection(lan.ID); got.Locality != netguard.External || got.ExternalConfirmed {
		t.Errorf("connection = %+v", got)
	}
	if s := e.svc.Status(ai.RoleChat); s.Reason != ai.ReasonNeedsConfirmation || s.Locality != "external" {
		t.Errorf("status = %+v", s)
	}
	if _, err := e.svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: userText("secret")}); !errors.Is(err, ai.ErrUnavailable) || e.dials.Load() != dials {
		t.Errorf("nothing may leave before the admin confirms: %v", err)
	}
}

func TestStaleProbeIsRunAgainByTheHealthCheck(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	m := e.model(c.ID, fakeai.ChatModel, ai.RoleChat)
	if _, err := e.svc.Bind(ctx, ai.RoleChat, ai.BindInput{ModelID: m.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.UpdateModel(ctx, m.ID, ai.ModelInput{Manual: &catalog.Profile{Chat: &catalog.ChatProfile{Temperature: ptr(false)}}}); err != nil {
		t.Fatal(err)
	}
	if s := e.svc.Status(ai.RoleChat); s.Reason != ai.ReasonProbePending {
		t.Fatalf("status = %+v", s)
	}
	tick(t, e.svc)
	if !e.svc.Status(ai.RoleChat).Available {
		t.Errorf("after the tick: %+v", e.svc.Status(ai.RoleChat))
	}
}

// --- beyond the plan's tests ------------------------------------------------------------------------

func (r *fakeResolver) Forget(host string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.hosts, host)
}

func TestHostThatNoLongerResolvesIsDown(t *testing.T) {
	e := newEnv(t)
	e.res.Set("gpu.lan", "10.0.0.5")
	lan, _ := e.svc.CreateConnection(context.Background(), ai.ConnectionInput{Name: ptr("Lan"), Preset: "openai-compatible", BaseURL: ptr("http://gpu.lan:8000/v1")})
	e.ready(ai.RoleChat, lan.ID, fakeai.ChatModel)
	e.res.Forget("gpu.lan")
	tick(t, e.svc)
	if got, _ := e.svc.Connection(lan.ID); got.Health != ai.HealthDown || !strings.Contains(got.HealthError, "does not resolve") {
		t.Errorf("connection = %+v", got)
	}
	if s := e.svc.Status(ai.RoleChat); s.Reason != ai.ReasonConnectionDown {
		t.Errorf("status = %+v", s)
	}
}

// A preset without a health path (rerank-http, cohere, jina, voyage) is checked with a TCP connection
// to the host and port of base_url.
func TestHealthWithoutAPathOpensATCPConnection(t *testing.T) {
	e := newEnv(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	c, err := e.svc.CreateConnection(context.Background(), ai.ConnectionInput{Name: ptr("Rerank"), Preset: "rerank-http", BaseURL: ptr("http://" + ln.Addr().String())})
	if err != nil {
		t.Fatal(err)
	}
	tick(t, e.svc)
	if got, _ := e.svc.Connection(c.ID); got.Health != ai.HealthUp {
		t.Errorf("listening: %+v", got)
	}
	_ = ln.Close()
	tick(t, e.svc)
	if got, _ := e.svc.Connection(c.ID); got.Health != ai.HealthDown || got.HealthError == "" {
		t.Errorf("closed: %+v", got)
	}
}

// The GET on a health path carries the connection's key, and 401 means down although it is below 500.
func TestHealthCheckSendsTheConnectionsKey(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer right-key" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":"bad key"}`)
			return
		}
		_, _ = io.WriteString(w, `{"status":"ok"}`)
	}))
	defer srv.Close()
	c, err := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Whisper"), Preset: "whispercpp", BaseURL: ptr(srv.URL), APIKey: ptr("wrong-key")})
	if err != nil {
		t.Fatal(err)
	}
	tick(t, e.svc)
	if got, _ := e.svc.Connection(c.ID); got.Health != ai.HealthDown || !strings.Contains(got.HealthError, "401") {
		t.Errorf("wrong key: %+v", got)
	}
	if _, err := e.svc.UpdateConnection(ctx, c.ID, ai.ConnectionInput{APIKey: ptr("right-key")}); err != nil {
		t.Fatal(err)
	}
	tick(t, e.svc)
	if got, _ := e.svc.Connection(c.ID); got.Health != ai.HealthUp {
		t.Errorf("right key: %+v", got)
	}
}

// listingPreset checks /health and lists the models only every 60 s (like openrouter).
const listingPreset = `id: listing
name: Listing
tier: 0
kind: local
base_url: ""
auth: bearer
roles: { chat: openai }
discovery: openai
list_seconds: 60
settings:
  health: { path: /health, root: true }
`

func TestPresetWithListSecondsListsTheModelsThatOften(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	cat, err := catalog.Load(fstest.MapFS{"presets/listing.yaml": {Data: []byte(listingPreset)}})
	if err != nil {
		t.Fatal(err)
	}
	var listed atomic.Bool
	var listings atomic.Int32
	listed.Store(true)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_, _ = io.WriteString(w, `{"status":"ok"}`)
		case "/v1/models":
			listings.Add(1)
			if listed.Load() {
				_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"m1"}]}`)
			} else {
				_, _ = io.WriteString(w, `{"object":"list","data":[]}`)
			}
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	var clock atomic.Int64
	clock.Store(time.Now().UnixNano())
	d := e.deps
	d.Catalog = cat
	d.Now = func() time.Time { return time.Unix(0, clock.Load()) }
	s, err := ai.New(e.cfg, d)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Lister"), Preset: "listing", BaseURL: ptr(srv.URL + "/v1")})
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.CreateModel(ctx, ai.ModelInput{ConnectionID: c.ID, Name: "m1", Roles: []ai.Role{ai.RoleChat}})
	if err != nil {
		t.Fatal(err)
	}
	ai.BindForTest(t, s, ai.RoleChat, m.ID)
	ai.ProbeForTest(t, s, m.ID, ai.RoleChat, ai.ProbePassed)
	before := listings.Load() // the discovery of CreateModel
	tick(t, s)
	if n := listings.Load() - before; n != 1 || !s.Status(ai.RoleChat).Available {
		t.Fatalf("first round: %d listings, %+v", n, s.Status(ai.RoleChat))
	}
	listed.Store(false)
	tick(t, s)
	if n := listings.Load() - before; n != 1 || !s.Status(ai.RoleChat).Available {
		t.Errorf("within 60 s: %d listings, %+v", n, s.Status(ai.RoleChat))
	}
	clock.Add(int64(61 * time.Second))
	tick(t, s)
	if n := listings.Load() - before; n != 2 || s.Status(ai.RoleChat).Reason != ai.ReasonModelMissing {
		t.Errorf("after 60 s: %d listings, %+v", n, s.Status(ai.RoleChat))
	}
}

func TestExternalConnectionsAreNotContactedUnderDeny(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.res.Set("api.example.test", "203.0.113.5")
	c, err := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Cloud"), Preset: "openai-compatible",
		BaseURL: ptr("http://api.example.test/v1"), ConfirmExternal: true, Budgets: allBudgets(ai.BudgetUnlimited)})
	if err != nil {
		t.Fatal(err)
	}
	dials := e.dials.Load()
	tick(t, e.svc)
	if e.dials.Load() == dials {
		t.Fatal("with allow, the health check must reach the external connection")
	}
	cfg := e.cfg
	cfg.External = "deny"
	denied := e.start(cfg)
	dials = e.dials.Load()
	tick(t, denied)
	if e.dials.Load() != dials {
		t.Error("with deny, nothing may reach an external connection")
	}
	if got, _ := denied.Connection(c.ID); got.Health != ai.HealthUp {
		t.Errorf("the health stays what it was: %+v", got)
	}
}

func TestHealthRoundsDoNotOverlap(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	entered := make(chan struct{}, 8)
	unblock := make(chan struct{})
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		entered <- struct{}{}
		<-unblock
		_, _ = io.WriteString(w, `{"status":"ok"}`)
	}))
	t.Cleanup(srv.Close)
	var once sync.Once
	release := func() { once.Do(func() { close(unblock) }) }
	t.Cleanup(release) // before srv.Close, which waits for the handlers
	if _, err := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Whisper"), Preset: "whispercpp", BaseURL: ptr(srv.URL)}); err != nil {
		t.Fatal(err)
	}
	first := make(chan error, 1)
	go func() { first <- e.svc.CheckHealth(ctx) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("the first round never reached the server")
	}
	second := make(chan error, 1)
	go func() { second <- e.svc.CheckHealth(ctx) }()
	select {
	case err := <-second:
		if err != nil {
			t.Errorf("second round: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Error("a round waited for the one in progress instead of returning")
	}
	if n := calls.Load(); n != 1 {
		t.Errorf("%d health requests while one round ran, want 1", n)
	}
	release()
	if err := <-first; err != nil {
		t.Fatal(err)
	}
	tick(t, e.svc)
	if n := calls.Load(); n < 2 {
		t.Errorf("a round after the first one ended must run: %d requests", n)
	}
}

func TestHealthTickKeepsJobsParkedOnASpentBudget(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	if _, err := e.svc.UpdateConnection(ctx, c.ID, ai.ConnectionInput{Budgets: ai.Budgets{ai.RoleChat: {Mode: ai.BudgetUnits, Limit: 1}}}); err != nil {
		t.Fatal(err)
	}
	e.ready(ai.RoleChat, c.ID, fakeai.ChatModel)
	if _, err := e.svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: userText("this spends the budget"), Background: true}); err != nil {
		t.Fatal(err)
	}
	e.queue.Reset()
	tick(t, e.svc)
	r := e.queue.Released()
	if countOf(r, "budget:chat") != 0 || countOf(r, "model:chat") != 1 {
		t.Errorf("released %v: the budget's jobs must stay parked, the model's go", r)
	}
}

// Each role's failing model gets the request of its own role: the fake answers 503 to that role only.
func TestFailingModelOfEachRoleIsCheckedWithItsOwnRequest(t *testing.T) {
	names := map[ai.Role]string{ai.RoleVision: fakeai.VisionModel, ai.RoleASR: fakeai.ASRModel,
		ai.RoleEmbed: fakeai.EmbedModel, ai.RoleRerank: fakeai.RerankModel}
	for _, role := range []ai.Role{ai.RoleVision, ai.RoleASR, ai.RoleEmbed, ai.RoleRerank} {
		t.Run(string(role), func(t *testing.T) {
			e := newEnv(t)
			c := e.fakeConn("Fake")
			m := e.ready(role, c.ID, names[role])
			ai.SetModelStateForTest(t, e.svc, m.ID, false, true)
			e.fake.Down(role, true)
			tick(t, e.svc)
			if s := e.svc.Status(role); s.Reason != ai.ReasonModelFailing {
				t.Errorf("still down: %+v", s)
			}
			e.fake.Down(role, false)
			tick(t, e.svc)
			if s := e.svc.Status(role); !s.Available {
				t.Errorf("answering again: %+v", s)
			}
		})
	}
}

// --- final review fixes -----------------------------------------------------------------------------

// Nothing reaches an external address an administrator has not confirmed: not in the round that
// finds the name now resolves outside, not in the rounds after it, not for a connection created
// external and left unconfirmed. Once confirmed, the checker reaches it.
func TestUnconfirmedExternalConnectionsAreNeverContacted(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.res.Set("gpu.lan", "10.0.0.5")
	lan, _ := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Lan"), Preset: "openai-compatible", BaseURL: ptr("http://gpu.lan:8000/v1"), APIKey: ptr("sk-lan")})
	e.ready(ai.RoleChat, lan.ID, fakeai.ChatModel)
	e.res.Set("gpu.lan", "203.0.113.9")
	e.res.Set("api.example.test", "203.0.113.5")
	cloud, err := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Cloud"), Preset: "openai-compatible", BaseURL: ptr("http://api.example.test/v1"), APIKey: ptr("sk-cloud")})
	if err != nil {
		t.Fatal(err)
	}
	dials := e.dials.Load()
	for range 3 {
		tick(t, e.svc)
	}
	if n := e.dials.Load() - dials; n != 0 {
		t.Fatalf("%d dials to unconfirmed external addresses", n)
	}
	if _, err := e.svc.UpdateConnection(ctx, cloud.ID, ai.ConnectionInput{ConfirmExternal: true, Budgets: allBudgets(ai.BudgetUnlimited)}); err != nil {
		t.Fatal(err)
	}
	tick(t, e.svc)
	if e.dials.Load() == dials {
		t.Error("a confirmed external connection is checked")
	}
	if got, _ := e.svc.Connection(cloud.ID); got.Health != ai.HealthUp {
		t.Errorf("confirmed connection = %+v", got)
	}
}

// A listing that fails is tried again five minutes later, not a whole list_seconds later.
func TestAFailedListingIsTriedAgainSoon(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	hourly := strings.Replace(listingPreset, "list_seconds: 60", "list_seconds: 3600", 1)
	cat, err := catalog.Load(fstest.MapFS{"presets/listing.yaml": {Data: []byte(hourly)}})
	if err != nil {
		t.Fatal(err)
	}
	var broken atomic.Bool
	var listings atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/health":
			_, _ = io.WriteString(w, `{"status":"ok"}`)
		case "/v1/models":
			listings.Add(1)
			if broken.Load() {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			_, _ = io.WriteString(w, `{"object":"list","data":[{"id":"m1"}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	var clock atomic.Int64
	clock.Store(time.Now().UnixNano())
	d := e.deps
	d.Catalog = cat
	d.Now = func() time.Time { return time.Unix(0, clock.Load()) }
	s, err := ai.New(e.cfg, d)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Lister"), Preset: "listing", BaseURL: ptr(srv.URL + "/v1")})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateModel(ctx, ai.ModelInput{ConnectionID: c.ID, Name: "m1", Roles: []ai.Role{ai.RoleChat}}); err != nil {
		t.Fatal(err)
	}
	broken.Store(true)
	before := listings.Load()
	tick(t, s) // the listing fails
	clock.Add(int64(6 * time.Minute))
	tick(t, s)
	if n := listings.Load() - before; n != 2 {
		t.Errorf("%d listings, want the failed one and another six minutes later", n)
	}
	broken.Store(false)
	clock.Add(int64(6 * time.Minute))
	tick(t, s) // succeeds: the next one is an hour away
	clock.Add(int64(30 * time.Minute))
	tick(t, s)
	if n := listings.Load() - before; n != 3 {
		t.Errorf("%d listings, want none within the hour after a good one", n)
	}
}

// A round that started before an administrator changed base_url writes nothing about the edited
// connection: not the locality of its old address, nor the health of its old address.
func TestAStaleRoundLeavesAnEditedConnectionAlone(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.res.Set("gpu.lan", "10.0.0.5")
	e.res.Set("gpu2.lan", "10.0.0.6")
	lan, _ := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Lan"), Preset: "openai-compatible", BaseURL: ptr("http://gpu.lan:8000/v1")})
	e.res.Set("gpu.lan", "203.0.113.9") // the old address now resolves outside
	ai.CheckConnectionWithStaleSnapshotForTest(t, e.svc, lan.ID, func() {
		if _, err := e.svc.UpdateConnection(ctx, lan.ID, ai.ConnectionInput{BaseURL: ptr("http://gpu2.lan:8000/v1")}); err != nil {
			t.Fatal(err)
		}
	})
	if got, _ := e.svc.Connection(lan.ID); got.Locality != netguard.Local || got.BaseURL != "http://gpu2.lan:8000/v1" {
		t.Errorf("after a stale round that saw the old address external: %+v", got)
	}
	e.res.Forget("gpu2.lan")
	e.res.Set("gpu3.lan", "10.0.0.7")
	ai.CheckConnectionWithStaleSnapshotForTest(t, e.svc, lan.ID, func() {
		if _, err := e.svc.UpdateConnection(ctx, lan.ID, ai.ConnectionInput{BaseURL: ptr("http://gpu3.lan:8000/v1")}); err != nil {
			t.Fatal(err)
		}
	})
	if got, _ := e.svc.Connection(lan.ID); got.Health == ai.HealthDown {
		t.Errorf("after a stale round that found the old address unresolvable: %+v", got)
	}
}
