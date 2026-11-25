// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/store/db"
)

func fp(v float64) *float64 { return &v }

func TestUnitsAndCost(t *testing.T) {
	price := &catalog.Price{InputPerMTok: fp(0.2), OutputPerMTok: fp(0.8), AudioPerMinute: fp(0.006), Per1KDocuments: fp(2)}
	cases := []struct {
		role  Role
		u     Usage
		units float64
		cost  float64
	}{
		{RoleChat, Usage{InputTokens: 1_000_000, OutputTokens: 500_000}, 1_500_000, 0.6},
		{RoleVision, Usage{InputTokens: 2000}, 2000, 0.0004},
		{RoleEmbed, Usage{InputTokens: 10}, 10, 0.000002},
		{RoleASR, Usage{AudioSeconds: 90}, 90, 0.009},
		{RoleRerank, Usage{Documents: 500, InputTokens: 9999}, 500, 1},
	}
	for _, tc := range cases {
		if got := unitsOf(tc.role, tc.u); got != tc.units {
			t.Errorf("%s units = %v, want %v", tc.role, got, tc.units)
		}
		if got := costOf(tc.role, tc.u, nil, price); got == nil || math.Abs(*got-tc.cost) > 1e-12 {
			t.Errorf("%s cost = %v, want %v", tc.role, got, tc.cost)
		}
	}
	if got := costOf(RoleChat, Usage{InputTokens: 10}, fp(0.5), price); *got != 0.5 {
		t.Errorf("the provider's report must win: %v", *got)
	}
	if got := costOf(RoleASR, Usage{AudioSeconds: 10}, nil, &catalog.Price{InputPerMTok: fp(1)}); got != nil {
		t.Errorf("asr without an audio price: %v", *got)
	}
	if got := costOf(RoleChat, Usage{InputTokens: 10}, nil, nil); got != nil {
		t.Errorf("no price: %v", *got)
	}
	for role, want := range map[Role]string{RoleChat: UnitTokens, RoleVision: UnitTokens, RoleEmbed: UnitTokens, RoleASR: UnitAudioSeconds, RoleRerank: UnitDocuments} {
		if UnitOf(role) != want {
			t.Errorf("UnitOf(%s) = %s", role, UnitOf(role))
		}
	}
}

func TestValidateBudgets(t *testing.T) {
	ok := Budgets{RoleChat: {Mode: BudgetUnits, Limit: 1e6}, RoleASR: {Mode: BudgetCost, Limit: 0}, RoleEmbed: {Mode: BudgetUnlimited}}
	if err := validateBudgets(ok); err != nil {
		t.Errorf("valid budgets: %v", err)
	}
	for name, b := range map[string]Budgets{
		"unknown role": {"tts": {Mode: BudgetUnlimited}},
		"unknown mode": {RoleChat: {Mode: "monthly", Limit: 1}},
		"negative":     {RoleChat: {Mode: BudgetUnits, Limit: -1}},
		"not finite":   {RoleChat: {Mode: BudgetCost, Limit: math.Inf(1)}},
	} {
		if err := validateBudgets(b); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
}

func TestBudgetExhaustion(t *testing.T) {
	cases := []struct {
		b    Budget
		s    spent
		want bool
	}{
		{Budget{Mode: BudgetUnlimited}, spent{Units: 1e12, Cost: 1e6}, false},
		{Budget{Mode: BudgetUnits, Limit: 100}, spent{Units: 99}, false},
		{Budget{Mode: BudgetUnits, Limit: 100}, spent{Units: 100}, true},
		{Budget{Mode: BudgetCost, Limit: 1.5}, spent{Units: 1e9, Cost: 1.49}, false},
		{Budget{Mode: BudgetCost, Limit: 1.5}, spent{Cost: 1.5}, true},
		{Budget{Mode: BudgetUnits, Limit: 0}, spent{}, true},
	}
	for i, tc := range cases {
		if got := tc.b.exhausted(tc.s); got != tc.want {
			t.Errorf("case %d: exhausted = %v", i, got)
		}
	}
}

func TestEstimate(t *testing.T) {
	price := &catalog.Price{InputPerMTok: fp(0.2)}
	e := estimate(RoleEmbed, 120, 3_000_000, price, &Budget{Mode: BudgetUnits, Limit: 2_000_000}, spent{Units: 10})
	if e.Calls != 120 || e.Units != 3_000_000 || e.Unit != UnitTokens || e.Cost == nil || math.Abs(*e.Cost-0.6) > 1e-12 || !e.ExceedsBudget {
		t.Errorf("estimate = %+v", e)
	}
	e = estimate(RoleASR, 3, 600, nil, &Budget{Mode: BudgetCost, Limit: 1}, spent{})
	if e.Cost != nil || e.ExceedsBudget || e.Unit != UnitAudioSeconds {
		t.Errorf("unknown price never exceeds a cost budget: %+v", e)
	}
	if e := estimate(RoleChat, 1, 10, price, nil, spent{}); e.ExceedsBudget {
		t.Errorf("no budget: %+v", e)
	}
}

func TestMeterRecordsAndSumsTodayInUTC(t *testing.T) {
	ctx, q := context.Background(), testQueries(t)
	c, _ := insertConnection(ctx, q, newConn("c"))
	m := newModel(t, q, c.ID, "qwen", RoleChat, RoleRerank)
	brt := time.FixedZone("BRT", -3*3600)
	now := time.Date(2026, 11, 22, 23, 30, 0, 0, brt) // already 2026-11-23 in UTC
	mt := meter{q: q, now: func() time.Time { return now }}
	for _, r := range []struct {
		role Role
		bg   bool
		u    Usage
		cost *float64
	}{
		{RoleChat, true, Usage{InputTokens: 100, OutputTokens: 20}, fp(0.01)},
		{RoleChat, true, Usage{InputTokens: 50, OutputTokens: 5}, nil},
		{RoleChat, false, Usage{InputTokens: 9000}, fp(1)},
		{RoleRerank, true, Usage{Documents: 64, InputTokens: 3000}, nil},
	} {
		if err := mt.record(ctx, c.ID, m.ID, r.role, r.bg, r.u, r.cost); err != nil {
			t.Fatal(err)
		}
	}
	got, err := mt.spentToday(ctx)
	if err != nil {
		t.Fatal(err)
	}
	chat, rerank := got[budgetKey{c.ID, RoleChat}], got[budgetKey{c.ID, RoleRerank}]
	if chat.Units != 175 || math.Abs(chat.Cost-0.01) > 1e-12 || rerank.Units != 64 {
		t.Errorf("spent = %+v", got)
	}
	rows, _ := q.ListAIUsage(ctx, db.ListAIUsageParams{
		FromDay: pgtype.Date{Time: time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC), Valid: true},
		ToDay:   pgtype.Date{Time: time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC), Valid: true}})
	if len(rows) != 3 {
		t.Errorf("rows on the UTC day = %d, want 3", len(rows))
	}
}
