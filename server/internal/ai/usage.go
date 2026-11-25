// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// The units roles are metered and budgeted in.
const (
	UnitTokens       = "tokens"        // chat, vision, embed
	UnitAudioSeconds = "audio_seconds" // asr
	UnitDocuments    = "documents"     // rerank
)

// UnitOf is the unit a role is metered and budgeted in (spec §9.6).
func UnitOf(role Role) string {
	switch role {
	case RoleASR:
		return UnitAudioSeconds
	case RoleRerank:
		return UnitDocuments
	}
	return UnitTokens
}

// unitsOf: input + output tokens, audio seconds or documents.
func unitsOf(role Role, u Usage) float64 {
	switch UnitOf(role) {
	case UnitAudioSeconds:
		return u.AudioSeconds
	case UnitDocuments:
		return float64(u.Documents)
	}
	return float64(u.InputTokens + u.OutputTokens)
}

// costOf is the cost of one call in US dollars: the provider's report when there is one, else the
// model's price (tokens per million, audio per minute, documents per thousand); nil when unknown.
func costOf(role Role, u Usage, reported *float64, p *catalog.Price) *float64 {
	if reported != nil {
		c := *reported
		return &c
	}
	if p == nil {
		return nil
	}
	var c float64
	switch UnitOf(role) {
	case UnitTokens:
		if p.InputPerMTok == nil && p.OutputPerMTok == nil {
			return nil
		}
		if p.InputPerMTok != nil {
			c += float64(u.InputTokens) * *p.InputPerMTok / 1e6
		}
		if p.OutputPerMTok != nil {
			c += float64(u.OutputTokens) * *p.OutputPerMTok / 1e6
		}
	case UnitAudioSeconds:
		if p.AudioPerMinute == nil {
			return nil
		}
		c = u.AudioSeconds / 60 * *p.AudioPerMinute
	case UnitDocuments:
		if p.Per1KDocuments == nil {
			return nil
		}
		c = float64(u.Documents) / 1000 * *p.Per1KDocuments
	}
	return &c
}

// validateBudgets: known roles and modes; units and cost need a finite limit >= 0.
func validateBudgets(b Budgets) error {
	for _, role := range slices.Sorted(maps.Keys(b)) {
		if _, err := ParseRole(string(role)); err != nil {
			return fmt.Errorf("budget for an unknown role %q", role)
		}
		budget := b[role]
		switch budget.Mode {
		case BudgetUnlimited:
		case BudgetUnits, BudgetCost:
			if math.IsNaN(budget.Limit) || math.IsInf(budget.Limit, 0) || budget.Limit < 0 {
				return fmt.Errorf("budget of %s: the limit must be a finite number of at least 0", role)
			}
		default:
			return fmt.Errorf("budget of %s: unknown mode %q (use %s, %s or %s)", role, budget.Mode, BudgetUnlimited, BudgetUnits, BudgetCost)
		}
	}
	return nil
}

// priceKnown: p prices the role's unit (tokens: either side; audio per minute; documents per
// thousand), so a budget in US dollars can be kept for it.
func priceKnown(p *catalog.Price, role Role) bool {
	if p == nil {
		return false
	}
	switch UnitOf(role) {
	case UnitAudioSeconds:
		return p.AudioPerMinute != nil
	case UnitDocuments:
		return p.Per1KDocuments != nil
	}
	return p.InputPerMTok != nil || p.OutputPerMTok != nil
}

// unmeasurable: b is in US dollars and ms has no price for the role's unit, so what its background
// work costs cannot be counted; such a budget holds that work as if it were spent (spec §9.6: cost
// "quando o preço é conhecido").
func unmeasurable(b Budget, ms *modelSnap, role Role) bool {
	return b.Mode == BudgetCost && !priceKnown(ms.profile.Price, role)
}

// priceUnknown is the refusal of a budget in dollars for a model without a price.
func priceUnknown(role Role, conn, model string) error {
	return invalid("price_unknown", fmt.Sprintf("the %s budget of %s is in US dollars and %s has no price for it: "+
		"set price in the model's manual profile, or use a budget in %s", role, conn, model, UnitOf(role)))
}

// spent is today's background usage of one connection and role.
type spent struct{ Units, Cost float64 }

// exhausted: the day's background usage reached the limit.
func (b Budget) exhausted(s spent) bool {
	switch b.Mode {
	case BudgetUnits:
		return s.Units >= b.Limit
	case BudgetCost:
		return s.Cost >= b.Limit
	}
	return false
}

// PendingWork reports the background work waiting for a role: calls and units of the role's unit
// (input tokens for token roles). The pipeline registers it with Service.SetPendingWork (Task 18).
type PendingWork func(ctx context.Context, role Role) (calls int64, units float64, err error)

// Estimate is what mass work would cost before it starts (spec §9.6).
type Estimate struct {
	Role          Role
	Calls         int64
	Units         float64
	Unit          string
	Cost          *float64 // nil when the price is unknown; token roles use the input price
	ExceedsBudget bool     // today's background usage plus this passes the budget
}

// estimate prices units of the role's unit and compares them with the budget.
func estimate(role Role, calls int64, units float64, p *catalog.Price, b *Budget, today spent) Estimate {
	e := Estimate{Role: role, Calls: calls, Units: units, Unit: UnitOf(role)}
	if p != nil {
		var per *float64
		var scale float64
		switch e.Unit {
		case UnitTokens:
			per, scale = p.InputPerMTok, 1e6
		case UnitAudioSeconds:
			per, scale = p.AudioPerMinute, 60
		case UnitDocuments:
			per, scale = p.Per1KDocuments, 1000
		}
		if per != nil {
			c := units / scale * *per
			e.Cost = &c
		}
	}
	if b != nil {
		switch b.Mode {
		case BudgetUnits:
			e.ExceedsBudget = today.Units+units > b.Limit
		case BudgetCost:
			e.ExceedsBudget = e.Cost != nil && today.Cost+*e.Cost > b.Limit
		}
	}
	return e
}

type budgetKey struct {
	Conn uuid.UUID
	Role Role
}

// meter writes ai_usage rows for the UTC day of now() and reads today's background totals.
type meter struct {
	q   *db.Queries
	now func() time.Time
}

// today is the UTC day of now.
func (m meter) today() pgtype.Date {
	t := m.now().UTC()
	return pgtype.Date{Time: time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC), Valid: true}
}

// nonNegative is u with any negative count a provider reported as zero: usage never refunds a budget.
func nonNegative(u Usage) Usage {
	u.InputTokens, u.OutputTokens, u.Documents = max(u.InputTokens, 0), max(u.OutputTokens, 0), max(u.Documents, 0)
	if !(u.AudioSeconds > 0) { // also NaN
		u.AudioSeconds = 0
	}
	return u
}

// record adds one call to the day's row of the connection, model, role and kind of work.
func (m meter) record(ctx context.Context, conn, model uuid.UUID, role Role, background bool, u Usage, cost *float64) error {
	u = nonNegative(u)
	c := 0.0
	if cost != nil && *cost > 0 {
		c = *cost
	}
	err := m.q.AddAIUsage(ctx, db.AddAIUsageParams{
		Day: m.today(), ConnectionID: conn, ModelID: model, Role: string(role), Background: background,
		Requests: 1, InputTokens: int64(u.InputTokens), OutputTokens: int64(u.OutputTokens),
		AudioSeconds: u.AudioSeconds, Documents: int64(u.Documents), EstimatedCost: c,
	})
	if err != nil {
		return fmt.Errorf("ai: record usage: %w", err)
	}
	return nil
}

// spentToday is today's background usage per connection and role, in the role's unit.
func (m meter) spentToday(ctx context.Context) (map[budgetKey]spent, error) {
	rows, err := m.q.SumAIBackgroundUsage(ctx, m.today())
	if err != nil {
		return nil, fmt.Errorf("ai: read usage: %w", err)
	}
	out := make(map[budgetKey]spent, len(rows))
	for _, r := range rows {
		role := Role(r.Role)
		s := spent{Cost: r.EstimatedCost}
		switch UnitOf(role) {
		case UnitAudioSeconds:
			s.Units = r.AudioSeconds
		case UnitDocuments:
			s.Units = float64(r.Documents)
		default:
			s.Units = float64(r.Tokens)
		}
		out[budgetKey{Conn: r.ConnectionID, Role: role}] = s
	}
	return out, nil
}
