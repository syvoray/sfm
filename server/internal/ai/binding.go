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

	"github.com/syvoray/sfm/server/internal/ai/netguard"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// BindInput binds a role to a model (spec §9.6).
type BindInput struct {
	ModelID         uuid.UUID
	Concurrency     *int                // 1 to 64; nil keeps the current value (2 on a role never bound)
	Uses            map[Use]UseSettings // overrides for the uses of the role; nil keeps the current ones
	ConfirmExternal bool                // required when the model's connection is external
	ConfirmEstimate bool                // required when Preview reports pending work
}

// Binding is a role's model and settings as the API shows them.
type Binding struct {
	Role        Role
	ModelID     *uuid.UUID
	Concurrency int
	Uses        map[Use]UseSettings // effective: DefaultUses with the overrides
	Status      RoleStatus
	UpdatedAt   time.Time
}

// Preview is what binding role to model would send out and cost (spec §9.6 and §9.7). It changes nothing.
type Preview struct {
	Role                      Role
	ModelID                   uuid.UUID
	External                  bool
	Provider                  string   // the connection's name
	Sends                     []string // what the role sends to its model (sends)
	NeedsExternalConfirmation bool
	NeedsEstimateConfirmation bool // Estimate.Calls > 0
	Estimate                  Estimate
}

// UsageRow is one metered day of one connection, model, role and kind of work.
type UsageRow struct {
	Day                       time.Time // UTC midnight
	ConnectionID, ModelID     uuid.UUID
	Role                      Role
	Background                bool
	Requests                  int64
	InputTokens, OutputTokens int64
	AudioSeconds              float64
	Documents                 int64
	EstimatedCost             float64
}

// BudgetState is today's state of one connection's budget for one role. Used is in the role's unit
// for unlimited and units, in US dollars for cost.
type BudgetState struct {
	ConnectionID uuid.UUID
	Role         Role
	Mode         string
	Limit        float64
	Used         float64
	Exhausted    bool
}

// Limits of a binding.
const (
	minRoleConcurrency = 1
	maxRoleConcurrency = 64
	minUseTimeoutMS    = 100
	maxTemperature     = 2.0
)

// reasoningLevels are the values of UseSettings.Reasoning ("" keeps the use's default).
var reasoningLevels = []string{"off", "low", "medium", "high"}

// sends is what each role sends to its model, for the confirmation of an external one (spec §9.7).
var sends = map[Role][]string{
	RoleChat:   {"file_text", "notes", "questions_with_passages"},
	RoleVision: {"images", "video_frames"},
	RoleASR:    {"audio"},
	RoleEmbed:  {"passages", "queries"},
	RoleRerank: {"queries", "candidate_passages"},
}

// Bindings is the binding of every role, in the order of Roles.
func (s *Service) Bindings() []Binding {
	sn := s.snap.Load()
	out := make([]Binding, 0, len(Roles))
	for _, role := range Roles {
		out = append(out, sn.binding(role))
	}
	return out
}

// binding is the role's row with its effective uses and status.
func (sn *snapshot) binding(role Role) Binding {
	rr := sn.roles[role]
	b := Binding{Role: role, Concurrency: rr.Concurrency, Uses: map[Use]UseSettings{}, Status: sn.status[role], UpdatedAt: rr.UpdatedAt}
	if rr.ModelID != nil {
		id := *rr.ModelID
		b.ModelID = &id
	}
	for _, use := range UsesOf(role) {
		b.Uses[use] = effectiveUse(use, rr.Uses)
	}
	return b
}

// checkRole refuses a role that is not one of the five.
func checkRole(role Role) error {
	if _, err := ParseRole(string(role)); err != nil {
		return invalid("invalid_roles", err.Error())
	}
	return nil
}

// Bind binds role to a model. The checks run in this order, and the first that fails is the error:
// the model exists (NotFound, not_found); it has the role (Invalid, role_not_served); Uses holds only
// uses of the role with valid values (Invalid, invalid_uses); the concurrency is 1 to 64 (Invalid,
// invalid_limits); an external connection is allowed (Invalid, external_denied), confirmed on the
// connection (Conflict, connection_not_confirmed) and confirmed for this binding (Conflict,
// external_confirmation_required); pending work is confirmed (Conflict, estimate_confirmation_required);
// and the capability test of the role passed: the latest one when it passed with the current
// fingerprint, else one run now (Conflict, probe_failed, with the test's error in the detail). Only
// then is the binding written, published and the role's parked jobs released.
func (s *Service) Bind(ctx context.Context, role Role, in BindInput) (Binding, error) {
	if err := checkRole(role); err != nil {
		return Binding{}, err
	}
	ms := s.snap.Load().modelByID[in.ModelID]
	if ms == nil {
		return Binding{}, notFound("model")
	}
	if !slices.Contains(ms.row.Roles, role) {
		return Binding{}, invalid("role_not_served", fmt.Sprintf("the model does not have the %s role", role))
	}
	if err := checkUses(role, in.Uses); err != nil {
		return Binding{}, err
	}
	if c := in.Concurrency; c != nil && (*c < minRoleConcurrency || *c > maxRoleConcurrency) {
		return Binding{}, invalid("invalid_limits", fmt.Sprintf("concurrency must be %d to %d", minRoleConcurrency, maxRoleConcurrency))
	}
	cs := ms.conn
	if cs.row.Locality == netguard.External {
		switch {
		case s.policy.DenyExternal:
			return Binding{}, invalid("external_denied", "the model's connection is outside the local network and SFM_AI_EXTERNAL is deny")
		case !cs.row.ExternalConfirmed:
			return Binding{}, conflict("connection_not_confirmed", "the model's connection is outside the local network; confirm the connection first")
		case !in.ConfirmExternal:
			return Binding{}, conflict("external_confirmation_required",
				fmt.Sprintf("binding %s sends data to %s, outside the local network; confirm it", role, cs.row.Name))
		}
	}
	if b, ok := cs.row.Budgets[role]; ok && unmeasurable(b, ms, role) {
		return Binding{}, priceUnknown(role, cs.row.Name, ms.row.Name)
	}
	p, err := s.preview(ctx, ms, role)
	if err != nil {
		return Binding{}, err
	}
	if p.NeedsEstimateConfirmation && !in.ConfirmEstimate {
		return Binding{}, conflict("estimate_confirmation_required",
			fmt.Sprintf("%d calls wait for the %s role; confirm the estimate", p.Estimate.Calls, role))
	}
	probe, ok := ms.probes[role]
	if !ok || probe.Outcome != ProbePassed || probe.Fingerprint != probeFingerprint(cs.row, ms.row, role, ms.adapters[role]) {
		// The administrator's test runs to its end and is kept even if the request ends meanwhile
		// (a proxy's timeout, a closed tab): the next Bind takes it instead of starting over. Its own
		// timeouts bound it.
		if probe, err = s.Probe(context.WithoutCancel(ctx), ms.row.ID, role); err != nil {
			return Binding{}, err
		}
	}
	if err := ctx.Err(); err != nil {
		return Binding{}, err // the request ended: the test is kept, nothing is bound
	}
	if probe.Outcome != ProbePassed {
		return Binding{}, conflict("probe_failed", fmt.Sprintf("the %s capability test did not pass: %s", role, probe.Error))
	}

	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	sn := s.snap.Load()
	if m := sn.modelByID[in.ModelID]; m == nil {
		return Binding{}, notFound("model") // deleted during the test
	} else if !slices.Contains(m.row.Roles, role) {
		return Binding{}, invalid("role_not_served", fmt.Sprintf("the model no longer has the %s role", role))
	}
	rr := sn.roles[role]
	rr.Role = role
	id := in.ModelID
	rr.ModelID = &id
	if in.Concurrency != nil {
		rr.Concurrency = *in.Concurrency
	}
	if in.Uses != nil {
		rr.Uses = in.Uses
	}
	if err := setRole(ctx, s.store.Queries(), rr); err != nil {
		if foreignKeyViolation(err) {
			return Binding{}, notFound("model")
		}
		return Binding{}, err
	}
	if err := s.reload(ctx, true); err != nil {
		return Binding{}, err
	}
	return s.snap.Load().binding(role), nil
}

// checkUses: only uses of role; reasoning off, low, medium or high; temperature 0 to 2; a positive
// max_output_tokens; timeout_ms of at least 100. A zero field keeps the use's default.
func checkUses(role Role, uses map[Use]UseSettings) error {
	for _, use := range slices.Sorted(maps.Keys(uses)) {
		u := uses[use]
		var problem string
		switch {
		case use.Role() != role:
			problem = fmt.Sprintf("%q is not a use of the %s role", use, role)
		case u.Reasoning != "" && !slices.Contains(reasoningLevels, u.Reasoning):
			problem = fmt.Sprintf("%s: reasoning must be off, low, medium or high", use)
		case u.Temperature != nil && (math.IsNaN(*u.Temperature) || *u.Temperature < 0 || *u.Temperature > maxTemperature):
			problem = fmt.Sprintf("%s: temperature must be 0 to 2", use)
		case u.MaxOutputTokens < 0:
			problem = fmt.Sprintf("%s: max_output_tokens must be at least 1", use)
		case u.TimeoutMS < 0 || u.TimeoutMS > 0 && u.TimeoutMS < minUseTimeoutMS:
			problem = fmt.Sprintf("%s: timeout_ms must be at least %d", use, minUseTimeoutMS)
		}
		if problem != "" {
			return invalid("invalid_uses", problem)
		}
	}
	return nil
}

// Unbind leaves role without a model, keeping its concurrency and uses; a role without a model stays
// as it is.
func (s *Service) Unbind(ctx context.Context, role Role) error {
	if err := checkRole(role); err != nil {
		return err
	}
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	rr := s.snap.Load().roles[role]
	if rr.ModelID == nil {
		return nil
	}
	rr.Role, rr.ModelID = role, nil
	if err := setRole(ctx, s.store.Queries(), rr); err != nil {
		return err
	}
	return s.reload(ctx, true)
}

// Preview is what binding role to model would send out and cost (spec §9.6 and §9.7); it changes
// nothing. The errors are Bind's first two.
func (s *Service) Preview(ctx context.Context, role Role, model uuid.UUID) (Preview, error) {
	if err := checkRole(role); err != nil {
		return Preview{}, err
	}
	ms := s.snap.Load().modelByID[model]
	if ms == nil {
		return Preview{}, notFound("model")
	}
	if !slices.Contains(ms.row.Roles, role) {
		return Preview{}, invalid("role_not_served", fmt.Sprintf("the model does not have the %s role", role))
	}
	return s.preview(ctx, ms, role)
}

func (s *Service) preview(ctx context.Context, ms *modelSnap, role Role) (Preview, error) {
	cs := ms.conn
	external := cs.row.Locality == netguard.External
	p := Preview{Role: role, ModelID: ms.row.ID, External: external, Provider: cs.row.Name,
		Sends: slices.Clone(sends[role]), NeedsExternalConfirmation: external}
	s.mu.Lock()
	pending := s.pending
	s.mu.Unlock()
	var calls int64
	var units float64
	if pending != nil {
		var err error
		if calls, units, err = pending(ctx, role); err != nil {
			return Preview{}, fmt.Errorf("ai: counting the work that waits for %s: %w", role, err)
		}
	}
	today, err := s.meter.spentToday(ctx)
	if err != nil {
		return Preview{}, err
	}
	var budget *Budget
	if b, ok := cs.row.Budgets[role]; ok {
		budget = &b
	}
	p.Estimate = estimate(role, calls, units, ms.profile.Price, budget, today[budgetKey{Conn: cs.row.ID, Role: role}])
	p.NeedsEstimateConfirmation = p.Estimate.Calls > 0
	return p, nil
}

// SetPendingWork registers how much background work waits for each role (the pipeline, P05).
// Without it the estimate counts no calls.
func (s *Service) SetPendingWork(fn PendingWork) {
	s.mu.Lock()
	s.pending = fn
	s.mu.Unlock()
}

// Usage returns the metered rows of the UTC days from..to, newest first, and today's budget states,
// one per role that has a budget on a connection (connections in their order, roles in Roles order).
// from after to is Invalid, invalid_range.
func (s *Service) Usage(ctx context.Context, from, to time.Time) ([]UsageRow, []BudgetState, error) {
	first, last := utcDay(from), utcDay(to)
	if first.After(last) {
		return nil, nil, invalid("invalid_range", "from must not be after to")
	}
	rows, err := s.store.Queries().ListAIUsage(ctx, db.ListAIUsageParams{
		FromDay: pgtype.Date{Time: first, Valid: true}, ToDay: pgtype.Date{Time: last, Valid: true}})
	if err != nil {
		return nil, nil, fmt.Errorf("ai: list usage: %w", err)
	}
	out := make([]UsageRow, 0, len(rows))
	for _, r := range rows {
		out = append(out, UsageRow{
			Day: r.Day.Time, ConnectionID: r.ConnectionID, ModelID: r.ModelID, Role: Role(r.Role), Background: r.Background,
			Requests: r.Requests, InputTokens: r.InputTokens, OutputTokens: r.OutputTokens, AudioSeconds: r.AudioSeconds,
			Documents: r.Documents, EstimatedCost: r.EstimatedCost,
		})
	}
	today, err := s.meter.spentToday(ctx)
	if err != nil {
		return nil, nil, err
	}
	states := []BudgetState{}
	sn := s.snap.Load()
	for _, cs := range sn.conns {
		for _, role := range Roles {
			b, ok := cs.row.Budgets[role]
			if !ok {
				continue
			}
			sp := today[budgetKey{Conn: cs.row.ID, Role: role}]
			used := sp.Units
			if b.Mode == BudgetCost {
				used = sp.Cost
			}
			exhausted := b.exhausted(sp)
			if ms := boundOn(sn, role, cs); ms != nil && unmeasurable(b, ms, role) {
				exhausted = true // its background work is held: what it costs cannot be counted
			}
			states = append(states, BudgetState{ConnectionID: cs.row.ID, Role: role, Mode: b.Mode, Limit: b.Limit,
				Used: used, Exhausted: exhausted})
		}
	}
	return out, states, nil
}

// boundOn is the model bound to role when it belongs to cs, else nil.
func boundOn(sn *snapshot, role Role, cs *connSnap) *modelSnap {
	rr := sn.roles[role]
	if rr.ModelID == nil {
		return nil
	}
	if ms := sn.modelByID[*rr.ModelID]; ms != nil && ms.row.ConnectionID == cs.row.ID {
		return ms
	}
	return nil
}

// utcDay is the UTC midnight of t's UTC day.
func utcDay(t time.Time) time.Time {
	t = t.UTC()
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}
