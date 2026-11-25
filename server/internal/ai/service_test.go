// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/fakeai"
)

func TestStatusReasonsInOrder(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	reason := func() string { return e.svc.Status(ai.RoleChat).Reason }
	if s := e.svc.Status(ai.RoleChat); s.Bound || s.Available || s.Reason != ai.ReasonNotConfigured || s.Locality != "" || s.Provider != "" {
		t.Errorf("unbound = %+v", s)
	}
	c := e.fakeConn("Fake")
	m := e.model(c.ID, fakeai.ChatModel, ai.RoleChat)
	ai.BindForTest(t, e.svc, ai.RoleChat, m.ID)
	if s := e.svc.Status(ai.RoleChat); !s.Bound || s.Reason != ai.ReasonProbePending || s.Locality != "local" || s.Provider != "Fake" || s.Model != fakeai.ChatModel {
		t.Errorf("bound = %+v", s)
	}
	ai.ProbeForTest(t, e.svc, m.ID, ai.RoleChat, ai.ProbeFailed)
	if reason() != ai.ReasonProbeFailed {
		t.Errorf("failed probe: %s", reason())
	}
	ai.ProbeForTest(t, e.svc, m.ID, ai.RoleChat, ai.ProbePassed)
	if s := e.svc.Status(ai.RoleChat); !s.Available || s.Reason != "" {
		t.Errorf("passed: %+v", s)
	}
	if _, err := e.svc.UpdateModel(ctx, m.ID, ai.ModelInput{Manual: &catalog.Profile{Chat: &catalog.ChatProfile{ContextTokens: ptr(8192)}}}); err != nil {
		t.Fatal(err)
	}
	if reason() != ai.ReasonProbePending {
		t.Errorf("a new manual profile makes the probe stale: %s", reason())
	}
	ai.ProbeForTest(t, e.svc, m.ID, ai.RoleChat, ai.ProbePassed)
	ai.SetModelStateForTest(t, e.svc, m.ID, false, true)
	if reason() != ai.ReasonModelFailing {
		t.Errorf("failing: %s", reason())
	}
	ai.SetModelStateForTest(t, e.svc, m.ID, true, true)
	if reason() != ai.ReasonModelMissing {
		t.Errorf("missing comes before failing: %s", reason())
	}
	ai.SetConnectionHealthForTest(t, e.svc, c.ID, ai.HealthDown)
	if reason() != ai.ReasonConnectionDown {
		t.Errorf("down: %s", reason())
	}
	if _, err := e.svc.UpdateConnection(ctx, c.ID, ai.ConnectionInput{Enabled: ptr(false)}); err != nil {
		t.Fatal(err)
	}
	if reason() != ai.ReasonConnectionDisabled {
		t.Errorf("disabled: %s", reason())
	}
}

func TestExternalStatusReasons(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.res.Set("api.example.test", "203.0.113.5")
	c, err := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Cloud"), Preset: "openai-compatible", BaseURL: ptr("http://api.example.test/v1")})
	if err != nil {
		t.Fatal(err)
	}
	m := e.model(c.ID, fakeai.ChatModel, ai.RoleChat)
	ai.BindForTest(t, e.svc, ai.RoleChat, m.ID)
	ai.ProbeForTest(t, e.svc, m.ID, ai.RoleChat, ai.ProbePassed)
	if s := e.svc.Status(ai.RoleChat); s.Reason != ai.ReasonNeedsConfirmation || s.Locality != "external" {
		t.Errorf("unconfirmed: %+v", s)
	}
	if _, err := e.svc.UpdateConnection(ctx, c.ID, ai.ConnectionInput{ConfirmExternal: true, Budgets: allBudgets(ai.BudgetUnlimited)}); err != nil {
		t.Fatal(err)
	}
	if s := e.svc.Status(ai.RoleChat); !s.Available {
		t.Errorf("confirmed: %+v", s)
	}
	denied := e.start(ai.Config{External: "deny", HealthInterval: time.Hour})
	if s := denied.Status(ai.RoleChat); s.Available || s.Reason != ai.ReasonExternalDenied {
		t.Errorf("deny: %+v", s)
	}
}

func TestStatusChangesArePublishedAndReleaseParkedJobs(t *testing.T) {
	e := newEnv(t)
	var mu sync.Mutex
	var seen []ai.RoleStatus
	e.svc.Subscribe(func(s ai.RoleStatus) {
		mu.Lock()
		defer mu.Unlock()
		seen = append(seen, s)
	})
	c := e.fakeConn("Fake")
	m := e.model(c.ID, fakeai.ChatModel, ai.RoleChat)
	n := len(e.hub.Events())
	e.queue.Reset()
	ai.BindForTest(t, e.svc, ai.RoleChat, m.ID)                  // not_configured -> probe_pending
	ai.ProbeForTest(t, e.svc, m.ID, ai.RoleChat, ai.ProbePassed) // -> available
	evs := e.hub.Events()[n:]
	if len(evs) != 2 {
		t.Fatalf("events = %d, want one per change", len(evs))
	}
	if evs[1].Type != ai.EventStatus || evs[1].UserID != nil || evs[1].SpaceID != nil {
		t.Errorf("event = %+v", evs[1])
	}
	got, _ := json.Marshal(evs[1].Data)
	want, _ := json.Marshal(e.svc.StatusPayload())
	if !bytes.Equal(got, want) {
		t.Errorf("event data %s\nwant %s", got, want)
	}
	if r := e.queue.Released(); !slices.Contains(r, "model:chat") || !slices.Contains(r, "nomodel:chat") {
		t.Errorf("released = %v", r)
	}
	mu.Lock()
	if len(seen) != 2 || seen[1].Role != ai.RoleChat || !seen[1].Available {
		t.Errorf("subscriber saw %+v", seen)
	}
	mu.Unlock()
	ai.ReloadForTest(t, e.svc)
	if len(e.hub.Events()) != n+2 {
		t.Error("a reload without changes must not publish")
	}
}

func TestAnotherProcessSeesChangesWithoutRepublishing(t *testing.T) {
	e := newEnv(t)
	other := e.start(e.cfg)
	ai.SetReloadIntervalForTest(other, 20*time.Millisecond)
	var seen atomic.Int32
	other.Subscribe(func(ai.RoleStatus) { seen.Add(1) })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = other.Run(ctx) }()
	c := e.fakeConn("Fake")
	m := e.model(c.ID, fakeai.ChatModel, ai.RoleChat)
	n := len(e.hub.Events())
	ai.BindForTest(t, e.svc, ai.RoleChat, m.ID)
	deadline := time.Now().Add(2 * time.Second)
	for !other.Status(ai.RoleChat).Bound {
		if time.Now().After(deadline) {
			t.Fatal("the other process never saw the binding")
		}
		time.Sleep(10 * time.Millisecond)
	}
	time.Sleep(60 * time.Millisecond)
	if got := len(e.hub.Events()) - n; got != 1 {
		t.Errorf("events = %d, want only the writer's", got)
	}
	if seen.Load() == 0 {
		t.Error("the local subscribers of the other process must still be told")
	}
}

func TestStatusPayloadShape(t *testing.T) {
	e := newEnv(t)
	got, _ := json.Marshal(e.svc.StatusPayload())
	unbound := `{"role":"%s","bound":false,"available":false,"provider":"","model":"","reason":"not_configured"}`
	var roles []string
	for _, r := range []string{"chat", "vision", "asr", "embed", "rerank"} {
		roles = append(roles, fmt.Sprintf(unbound, r))
	}
	want := `{"roles":[` + strings.Join(roles, ",") + `],"query_understanding":false}`
	if string(got) != want {
		t.Errorf("payload:\n%s\nwant:\n%s", got, want)
	}
}

// --- final review fixes -----------------------------------------------------------------------------

// Run's periodic reload can see this process's own change before the write's own reload does: the
// own reload still publishes it and releases the jobs parked on the role.
func TestARunReloadInBetweenDoesNotSwallowTheOwnEvent(t *testing.T) {
	e := newEnv(t)
	c := e.fakeConn("Fake")
	m := e.model(c.ID, fakeai.ChatModel, ai.RoleChat)
	ai.BindForTest(t, e.svc, ai.RoleChat, m.ID)
	if e.svc.Status(ai.RoleChat).Available {
		t.Fatal("the role must wait for its test")
	}
	before := len(e.hub.Events())
	e.queue.Reset()
	ai.InsertProbeWithoutReloadForTest(t, e.svc, m.ID, ai.RoleChat, catalog.Profile{}) // this process's write...
	ai.ReloadForTest(t, e.svc)                                                         // ...seen first by Run's reload
	ai.ReloadOwnForTest(t, e.svc)                                                      // ...then by the write's own reload
	if !e.svc.Status(ai.RoleChat).Available {
		t.Fatalf("status = %+v", e.svc.Status(ai.RoleChat))
	}
	if n := len(e.hub.Events()) - before; n != 1 {
		t.Errorf("%d events, want the one of the change", n)
	}
	if r := e.queue.Released(); !slices.Contains(r, "model:chat") || !slices.Contains(r, "nomodel:chat") {
		t.Errorf("released %v", r)
	}
}
