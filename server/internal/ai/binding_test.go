// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai_test

import (
	"context"
	"errors"
	"math"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/fakeai"
)

func TestBindRunsTheProbeAndBinds(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	m := e.model(c.ID, fakeai.ChatModel, ai.RoleChat)
	b, err := e.svc.Bind(ctx, ai.RoleChat, ai.BindInput{ModelID: m.ID})
	if err != nil || !b.Status.Available || *b.ModelID != m.ID || b.Concurrency != 2 {
		t.Fatalf("binding = %+v, %v", b, err)
	}
	first, _ := e.svc.Model(m.ID)
	if len(first.Probes) != 1 || first.Probes[0].Outcome != ai.ProbePassed {
		t.Fatalf("probes = %+v", first.Probes)
	}
	if !reflect.DeepEqual(b.Uses, map[ai.Use]ai.UseSettings{ai.UseAnalyze: ai.DefaultUses[ai.UseAnalyze],
		ai.UseQuery: ai.DefaultUses[ai.UseQuery], ai.UseAsk: ai.DefaultUses[ai.UseAsk]}) {
		t.Errorf("uses = %+v", b.Uses)
	}
	b, err = e.svc.Bind(ctx, ai.RoleChat, ai.BindInput{ModelID: m.ID, Concurrency: ptr(4), Uses: map[ai.Use]ai.UseSettings{ai.UseAsk: {Reasoning: "high"}}})
	if err != nil || b.Concurrency != 4 || b.Uses[ai.UseAsk].Reasoning != "high" || b.Uses[ai.UseAsk].MaxOutputTokens != 1024 ||
		!reflect.DeepEqual(b.Uses[ai.UseAnalyze], ai.DefaultUses[ai.UseAnalyze]) {
		t.Errorf("overrides = %+v, %v", b, err)
	}
	if again, _ := e.svc.Model(m.ID); again.Probes[0].ID != first.Probes[0].ID {
		t.Error("a fresh passed probe must not be run again")
	}
}

func TestBindRefusesAModelThatFailedItsProbe(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	srv := truncatingRuntime(t)
	c, _ := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Small"), Preset: "openai-compatible", BaseURL: ptr(srv.URL + "/v1")})
	m := e.model(c.ID, "small", ai.RoleChat)
	_, err := e.svc.Bind(ctx, ai.RoleChat, ai.BindInput{ModelID: m.ID})
	wantAppErr(t, err, apperr.Conflict, "probe_failed")
	var ae *apperr.Error
	if errors.As(err, &ae) && !strings.Contains(ae.Detail, "context_tokens") {
		t.Errorf("the refusal must say what to adjust: %q", ae.Detail)
	}
	if s := e.svc.Status(ai.RoleChat); s.Bound {
		t.Errorf("status = %+v", s)
	}
}

func TestBindingAnExternalModelNeedsBothConfirmations(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.res.Set("api.example.test", "203.0.113.5")
	c, _ := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Cloud"), Preset: "openai-compatible", BaseURL: ptr("http://api.example.test/v1")})
	m := e.model(c.ID, fakeai.EmbedModel, ai.RoleEmbed)
	_, err := e.svc.Bind(ctx, ai.RoleEmbed, ai.BindInput{ModelID: m.ID, ConfirmExternal: true})
	wantAppErr(t, err, apperr.Conflict, "connection_not_confirmed")
	if _, err := e.svc.UpdateConnection(ctx, c.ID, ai.ConnectionInput{ConfirmExternal: true, Budgets: allBudgets(ai.BudgetUnlimited)}); err != nil {
		t.Fatal(err)
	}
	p, err := e.svc.Preview(ctx, ai.RoleEmbed, m.ID)
	if err != nil || !p.External || !p.NeedsExternalConfirmation || p.Provider != "Cloud" || !slices.Equal(p.Sends, []string{"passages", "queries"}) {
		t.Errorf("preview = %+v, %v", p, err)
	}
	_, err = e.svc.Bind(ctx, ai.RoleEmbed, ai.BindInput{ModelID: m.ID})
	wantAppErr(t, err, apperr.Conflict, "external_confirmation_required")
	if b, err := e.svc.Bind(ctx, ai.RoleEmbed, ai.BindInput{ModelID: m.ID, ConfirmExternal: true}); err != nil || !b.Status.Available || b.Status.Locality != "external" {
		t.Errorf("confirmed binding = %+v, %v", b, err)
	}
}

func TestBindAsksForTheEstimateWhenWorkIsPending(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	if _, err := e.svc.UpdateConnection(ctx, c.ID, ai.ConnectionInput{Budgets: ai.Budgets{ai.RoleEmbed: {Mode: ai.BudgetUnits, Limit: 2e6}}}); err != nil {
		t.Fatal(err)
	}
	m, err := e.svc.CreateModel(ctx, ai.ModelInput{ConnectionID: c.ID, Name: fakeai.EmbedModel, Roles: []ai.Role{ai.RoleEmbed},
		Manual: &catalog.Profile{Price: &catalog.Price{InputPerMTok: ptr(0.2)}}})
	if err != nil {
		t.Fatal(err)
	}
	e.svc.SetPendingWork(func(_ context.Context, role ai.Role) (int64, float64, error) {
		if role == ai.RoleEmbed {
			return 120, 3e6, nil
		}
		return 0, 0, nil
	})
	p, err := e.svc.Preview(ctx, ai.RoleEmbed, m.ID)
	if err != nil || !p.NeedsEstimateConfirmation || p.NeedsExternalConfirmation || p.Estimate.Calls != 120 || p.Estimate.Units != 3e6 ||
		p.Estimate.Unit != ai.UnitTokens || p.Estimate.Cost == nil || math.Abs(*p.Estimate.Cost-0.6) > 1e-9 || !p.Estimate.ExceedsBudget {
		t.Errorf("preview = %+v, %v", p, err)
	}
	_, err = e.svc.Bind(ctx, ai.RoleEmbed, ai.BindInput{ModelID: m.ID})
	wantAppErr(t, err, apperr.Conflict, "estimate_confirmation_required")
	if _, err := e.svc.Bind(ctx, ai.RoleEmbed, ai.BindInput{ModelID: m.ID, ConfirmEstimate: true}); err != nil {
		t.Errorf("confirmed: %v", err)
	}
}

func TestBindValidatesTheInput(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	m := e.model(c.ID, fakeai.ChatModel, ai.RoleChat)
	cases := []struct {
		name string
		role ai.Role
		in   ai.BindInput
		kind apperr.Kind
		code string
	}{
		{"unknown model", ai.RoleChat, ai.BindInput{ModelID: uuid.Must(uuid.NewV7())}, apperr.NotFound, "not_found"},
		{"role the model lacks", ai.RoleEmbed, ai.BindInput{ModelID: m.ID}, apperr.Invalid, "role_not_served"},
		{"use of another role", ai.RoleChat, ai.BindInput{ModelID: m.ID, Uses: map[ai.Use]ai.UseSettings{ai.UseDescribeImage: {}}}, apperr.Invalid, "invalid_uses"},
		{"temperature", ai.RoleChat, ai.BindInput{ModelID: m.ID, Uses: map[ai.Use]ai.UseSettings{ai.UseAsk: {Temperature: ptr(3.0)}}}, apperr.Invalid, "invalid_uses"},
		{"reasoning", ai.RoleChat, ai.BindInput{ModelID: m.ID, Uses: map[ai.Use]ai.UseSettings{ai.UseAsk: {Reasoning: "max"}}}, apperr.Invalid, "invalid_uses"},
		{"concurrency", ai.RoleChat, ai.BindInput{ModelID: m.ID, Concurrency: ptr(0)}, apperr.Invalid, "invalid_limits"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := e.svc.Bind(ctx, tc.role, tc.in)
			wantAppErr(t, err, tc.kind, tc.code)
		})
	}
}

func TestUnbind(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	e.ready(ai.RoleChat, c.ID, fakeai.ChatModel)
	n := len(e.hub.Events())
	if err := e.svc.Unbind(ctx, ai.RoleChat); err != nil {
		t.Fatal(err)
	}
	if s := e.svc.Status(ai.RoleChat); s.Bound || s.Reason != ai.ReasonNotConfigured || len(e.hub.Events()) != n+1 {
		t.Errorf("status = %+v, %d events", s, len(e.hub.Events())-n)
	}
	if err := e.svc.Unbind(ctx, ai.RoleChat); err != nil {
		t.Errorf("unbinding twice: %v", err)
	}
	if bs := e.svc.Bindings(); len(bs) != 5 || bs[0].Role != ai.RoleChat || bs[0].ModelID != nil {
		t.Errorf("bindings = %+v", bs)
	}
}

func TestUsageReportsTodaysBudgets(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	if _, err := e.svc.UpdateConnection(ctx, c.ID, ai.ConnectionInput{Budgets: ai.Budgets{ai.RoleChat: {Mode: ai.BudgetUnits, Limit: 1000}}}); err != nil {
		t.Fatal(err)
	}
	e.ready(ai.RoleChat, c.ID, fakeai.ChatModel)
	res, err := e.svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: userText("hello there"), Background: true})
	if err != nil {
		t.Fatal(err)
	}
	today := time.Now().UTC()
	rows, budgets, err := e.svc.Usage(ctx, today.AddDate(0, 0, -29), today)
	if err != nil || len(rows) != 1 || !rows[0].Background || rows[0].Requests != 1 || rows[0].InputTokens != int64(res.Usage.InputTokens) {
		t.Fatalf("rows = %+v, %v", rows, err)
	}
	want := ai.BudgetState{ConnectionID: c.ID, Role: ai.RoleChat, Mode: ai.BudgetUnits, Limit: 1000,
		Used: float64(res.Usage.InputTokens + res.Usage.OutputTokens)}
	if len(budgets) != 1 || budgets[0] != want {
		t.Errorf("budgets = %+v, want %+v", budgets, want)
	}
}

func TestAttachQueueSchedulesTheHealthCheck(t *testing.T) {
	e := newEnv(t)
	e.queue.mu.Lock()
	defer e.queue.mu.Unlock()
	if e.queue.every["ai.health"] == nil {
		t.Error("the health check is not scheduled")
	}
}

// --- beyond the plan's tests ------------------------------------------------------------------------

func TestBindingMethodsRefuseAnUnknownRole(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	_, err := e.svc.Bind(ctx, "tts", ai.BindInput{ModelID: uuid.Must(uuid.NewV7())})
	wantAppErr(t, err, apperr.Invalid, "invalid_roles")
	wantAppErr(t, e.svc.Unbind(ctx, "tts"), apperr.Invalid, "invalid_roles")
	_, err = e.svc.Preview(ctx, "tts", uuid.Must(uuid.NewV7()))
	wantAppErr(t, err, apperr.Invalid, "invalid_roles")
}

func TestBindValidatesTheRemainingUseSettings(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	m := e.model(c.ID, fakeai.ChatModel, ai.RoleChat)
	for name, u := range map[string]ai.UseSettings{
		"negative temperature": {Temperature: ptr(-0.1)},
		"NaN temperature":      {Temperature: ptr(math.NaN())},
		"negative max tokens":  {MaxOutputTokens: -1},
		"short timeout":        {TimeoutMS: 99},
		"negative timeout":     {TimeoutMS: -5},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := e.svc.Bind(ctx, ai.RoleChat, ai.BindInput{ModelID: m.ID, Uses: map[ai.Use]ai.UseSettings{ai.UseAsk: u}})
			wantAppErr(t, err, apperr.Invalid, "invalid_uses")
		})
	}
	_, err := e.svc.Bind(ctx, ai.RoleChat, ai.BindInput{ModelID: m.ID, Concurrency: ptr(65)})
	wantAppErr(t, err, apperr.Invalid, "invalid_limits")
	b, err := e.svc.Bind(ctx, ai.RoleChat, ai.BindInput{ModelID: m.ID, Concurrency: ptr(64),
		Uses: map[ai.Use]ai.UseSettings{ai.UseQuery: {Temperature: ptr(2.0), TimeoutMS: 100, MaxOutputTokens: 1, Reasoning: "medium"}}})
	if err != nil || b.Concurrency != 64 || *b.Uses[ai.UseQuery].Temperature != 2 || b.Uses[ai.UseQuery].TimeoutMS != 100 {
		t.Errorf("the limits themselves are valid: %+v, %v", b, err)
	}
}

// Uses given replace the overrides; nil keeps them; an empty map goes back to the defaults. Unbinding
// keeps the concurrency and the overrides for the next model.
func TestBindingOverridesLiveWithTheRole(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	m := e.model(c.ID, fakeai.ChatModel, ai.RoleChat)
	high := map[ai.Use]ai.UseSettings{ai.UseAsk: {Reasoning: "high"}}
	if _, err := e.svc.Bind(ctx, ai.RoleChat, ai.BindInput{ModelID: m.ID, Concurrency: ptr(3), Uses: high}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Unbind(ctx, ai.RoleChat); err != nil {
		t.Fatal(err)
	}
	if b := e.svc.Bindings()[0]; b.Concurrency != 3 || b.Uses[ai.UseAsk].Reasoning != "high" {
		t.Errorf("after unbinding: %+v", b)
	}
	b, err := e.svc.Bind(ctx, ai.RoleChat, ai.BindInput{ModelID: m.ID})
	if err != nil || b.Concurrency != 3 || b.Uses[ai.UseAsk].Reasoning != "high" {
		t.Errorf("nil keeps them: %+v, %v", b, err)
	}
	b, err = e.svc.Bind(ctx, ai.RoleChat, ai.BindInput{ModelID: m.ID, Uses: map[ai.Use]ai.UseSettings{}})
	if err != nil || !reflect.DeepEqual(b.Uses[ai.UseAsk], ai.DefaultUses[ai.UseAsk]) {
		t.Errorf("an empty map resets them: %+v, %v", b, err)
	}
}

func TestBindingUsesAreTheCallersOwn(t *testing.T) {
	e := newEnv(t)
	b := e.svc.Bindings()[0]
	*b.Uses[ai.UseAsk].Temperature = 1.9
	if got := *ai.DefaultUses[ai.UseAsk].Temperature; got != 0.3 {
		t.Errorf("DefaultUses changed through a binding: %v", got)
	}
}

func TestUsageRefusesARangeThatEndsBeforeItStarts(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	now := time.Now()
	_, _, err := e.svc.Usage(ctx, now, now.AddDate(0, 0, -1))
	wantAppErr(t, err, apperr.Invalid, "invalid_range")
	rows, budgets, err := e.svc.Usage(ctx, now, now)
	if err != nil || len(rows) != 0 || budgets == nil || len(budgets) != 0 {
		t.Errorf("one day: %v, %v, %v", rows, budgets, err)
	}
}

// An unlimited budget is reported too, in the role's unit; a cost budget in dollars.
func TestUsageReportsEveryKindOfBudget(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	if _, err := e.svc.UpdateConnection(ctx, c.ID, ai.ConnectionInput{Budgets: ai.Budgets{
		ai.RoleChat: {Mode: ai.BudgetCost, Limit: 0.5}, ai.RoleEmbed: {Mode: ai.BudgetUnlimited}}}); err != nil {
		t.Fatal(err)
	}
	e.readyWith(ai.RoleChat, c.ID, fakeai.ChatModel, &catalog.Profile{Price: &catalog.Price{InputPerMTok: ptr(1e5), OutputPerMTok: ptr(1e5)}})
	res, err := e.svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: userText("hello there"), Background: true})
	if err != nil {
		t.Fatal(err)
	}
	_, budgets, err := e.svc.Usage(ctx, time.Now(), time.Now())
	cost := float64(res.Usage.InputTokens+res.Usage.OutputTokens) * 1e5 / 1e6
	if err != nil || len(budgets) != 2 || budgets[0].Role != ai.RoleChat || math.Abs(budgets[0].Used-cost) > 1e-9 ||
		budgets[0].Exhausted != (cost >= 0.5) || budgets[1].Role != ai.RoleEmbed || budgets[1].Mode != ai.BudgetUnlimited || budgets[1].Exhausted {
		t.Errorf("budgets = %+v (cost %v), %v", budgets, cost, err)
	}
}

// --- final review fixes -----------------------------------------------------------------------------

// A budget in US dollars can only be kept with the model's price for the role's unit: Bind and the
// connection refuse it for a model without one, and a binding made around them (the bootstrap file)
// keeps its background work parked, as if the budget were spent.
func TestACostBudgetNeedsThePrice(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	if _, err := e.svc.UpdateConnection(ctx, c.ID, ai.ConnectionInput{Budgets: ai.Budgets{ai.RoleChat: {Mode: ai.BudgetCost, Limit: 1}}}); err != nil {
		t.Fatal(err)
	}
	m := e.model(c.ID, fakeai.ChatModel, ai.RoleChat)
	_, err := e.svc.Bind(ctx, ai.RoleChat, ai.BindInput{ModelID: m.ID})
	wantAppErr(t, err, apperr.Invalid, "price_unknown")

	ai.BindForTest(t, e.svc, ai.RoleChat, m.ID) // as the bootstrap file does
	ai.ProbeForTest(t, e.svc, m.ID, ai.RoleChat, ai.ProbePassed)
	if _, err := e.svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: userText("bg"), Background: true}); !errors.Is(err, ai.ErrBudget) {
		t.Errorf("background work without a price: %v", err)
	}
	if _, err := e.svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: userText("ask")}); err != nil {
		t.Errorf("interactive work is never held by the budget: %v", err)
	}
	if _, budgets, _ := e.svc.Usage(ctx, time.Now(), time.Now()); len(budgets) != 1 || !budgets[0].Exhausted {
		t.Errorf("budgets = %+v", budgets)
	}
	e.queue.Reset()
	tick(t, e.svc)
	if slices.Contains(e.queue.Released(), "budget:chat") {
		t.Errorf("released %v", e.queue.Released())
	}
	if _, err := e.svc.UpdateConnection(ctx, c.ID, ai.ConnectionInput{Budgets: ai.Budgets{ai.RoleChat: {Mode: ai.BudgetCost, Limit: 2}}}); err == nil {
		t.Error("a budget in dollars for a bound model without a price must be refused")
	} else {
		wantAppErr(t, err, apperr.Invalid, "price_unknown")
	}
	priced := e.readyWith(ai.RoleVision, c.ID, fakeai.VisionModel, &catalog.Profile{Price: &catalog.Price{InputPerMTok: ptr(0.1)}})
	if _, err := e.svc.UpdateConnection(ctx, c.ID, ai.ConnectionInput{Budgets: ai.Budgets{
		ai.RoleChat: {Mode: ai.BudgetUnits, Limit: 1e6}, ai.RoleVision: {Mode: ai.BudgetCost, Limit: 1}}}); err != nil {
		t.Errorf("a priced model takes a budget in dollars: %v", err)
	}
	if _, err := e.svc.Bind(ctx, ai.RoleVision, ai.BindInput{ModelID: priced.ID}); err != nil {
		t.Errorf("binding a priced model: %v", err)
	}
}

// A confirmed external connection keeps a budget for every role of its preset.
func TestAConfirmedExternalConnectionKeepsItsBudgets(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.res.Set("api.example.test", "203.0.113.5")
	c, err := e.svc.CreateConnection(ctx, ai.ConnectionInput{Name: ptr("Cloud"), Preset: "openai-compatible",
		BaseURL: ptr("http://api.example.test/v1"), ConfirmExternal: true, Budgets: allBudgets(ai.BudgetUnlimited)})
	if err != nil {
		t.Fatal(err)
	}
	_, err = e.svc.UpdateConnection(ctx, c.ID, ai.ConnectionInput{Budgets: ai.Budgets{}})
	wantAppErr(t, err, apperr.Invalid, "budget_required")
	if got, _ := e.svc.Connection(c.ID); len(got.Budgets) != 5 || !got.ExternalConfirmed {
		t.Errorf("connection = %+v", got)
	}
}

// Deleting a model keeps its usage: the cost history and today's background usage of the connection,
// which its budget counts.
func TestDeletingAModelKeepsItsUsage(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	c := e.fakeConn("Fake")
	if _, err := e.svc.UpdateConnection(ctx, c.ID, ai.ConnectionInput{Budgets: ai.Budgets{ai.RoleChat: {Mode: ai.BudgetUnits, Limit: 1e6}}}); err != nil {
		t.Fatal(err)
	}
	m := e.ready(ai.RoleChat, c.ID, fakeai.ChatModel)
	if _, err := e.svc.Chat(ctx, ai.RoleChat, ai.ChatRequest{Messages: userText("spend"), Background: true}); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Unbind(ctx, ai.RoleChat); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.DeleteModel(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	rows, budgets, err := e.svc.Usage(ctx, time.Now(), time.Now())
	if err != nil || len(rows) != 1 || rows[0].ModelID != m.ID || len(budgets) != 1 || budgets[0].Used == 0 {
		t.Errorf("rows = %+v, budgets = %+v, %v", rows, budgets, err)
	}
}
