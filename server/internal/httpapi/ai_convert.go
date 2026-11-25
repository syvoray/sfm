// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"time"

	openapi_types "github.com/oapi-codegen/runtime/types"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

// Enums cross by type conversion (gen.AiRole(r)), never by the generated constants, whose names
// change when another enum of the contract shares a value. Profiles, budgets, options and use
// settings cross through encoding/json: the generator makes anonymous structs of them, with the
// service's JSON shape.

// viaJSON copies src into dst through encoding/json.
func viaJSON(src, dst any) error {
	raw, err := json.Marshal(src)
	if err != nil {
		return fmt.Errorf("httpapi: %w", err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("httpapi: %w", err)
	}
	return nil
}

// optional is s as a pointer, nil when empty.
func optional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// nonEmpty is the request's optional text, nil when absent or empty.
func nonEmpty(s *string) *string {
	if s == nil || *s == "" {
		return nil
	}
	return s
}

func intPtr(v *int32) *int {
	if v == nil {
		return nil
	}
	n := int(*v)
	return &n
}

func roleOf(s string) (ai.Role, error) {
	r, err := ai.ParseRole(s)
	if err != nil {
		return "", apperr.New(apperr.Invalid, "invalid_roles", err.Error())
	}
	return r, nil
}

func aiRoles(roles []ai.Role) []gen.AiRole {
	out := make([]gen.AiRole, 0, len(roles))
	for _, r := range roles {
		out = append(out, gen.AiRole(r))
	}
	return out
}

// --- responses --------------------------------------------------------------------------------------

func aiRoleStatus(s ai.RoleStatus) gen.AiRoleStatus {
	out := gen.AiRoleStatus{Role: gen.AiRole(s.Role), Bound: s.Bound, Available: s.Available, Provider: s.Provider, Model: s.Model}
	if s.Locality != "" {
		l := gen.AiRoleStatusLocality(s.Locality)
		out.Locality = &l
	}
	if s.Reason != "" {
		r := gen.AiRoleStatusReason(s.Reason)
		out.Reason = &r
	}
	return out
}

func aiStatus(p ai.StatusPayload) gen.AiStatus {
	out := gen.AiStatus{Roles: make([]gen.AiRoleStatus, 0, len(p.Roles)), QueryUnderstanding: p.QueryUnderstanding}
	for _, s := range p.Roles {
		out.Roles = append(out.Roles, aiRoleStatus(s))
	}
	return out
}

// aiPreset lists the preset's roles in the order of ai.Roles.
func aiPreset(p catalog.Preset) gen.AiPreset {
	out := gen.AiPreset{
		Id: p.ID, Name: p.Name, Tier: int32(p.Tier), Kind: gen.AiPresetKind(p.Kind), BaseUrl: p.BaseURL,
		Auth: gen.AiPresetAuth(p.Auth), Notes: optional(p.Notes), PrivacyNote: optional(p.PrivacyNote),
		DiscoversModels: p.Discovery != catalog.DiscoveryNone, LoadOnDemand: p.LoadOnDemand,
		Roles: []gen.AiPresetRole{},
	}
	for _, r := range ai.Roles {
		if a, ok := p.Roles[string(r)]; ok {
			out.Roles = append(out.Roles, gen.AiPresetRole{Role: gen.AiRole(r), Adapter: gen.AiPresetRoleAdapter(a)})
		}
	}
	return out
}

func aiConnection(c ai.Connection) (gen.AiConnection, error) {
	out := gen.AiConnection{
		Id: c.ID, Name: c.Name, Preset: c.Preset, BaseUrl: c.BaseURL, HasCredential: c.HasCredential,
		ExtraHeaderNames: c.ExtraHeaderNames, Locality: gen.AiConnectionLocality(c.Locality),
		ExternalConfirmed: c.ExternalConfirmed, MaxConcurrency: int32(c.MaxConcurrency),
		RequestsPerMinute: int32(c.RequestsPerMinute), Enabled: c.Enabled, Health: gen.AiConnectionHealth(c.Health),
		HealthError: optional(c.HealthError), HealthCheckedAt: c.HealthCheckedAt, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt,
		Options: map[string]any{},
	}
	if len(c.Options) > 0 {
		if err := json.Unmarshal(c.Options, &out.Options); err != nil {
			return gen.AiConnection{}, fmt.Errorf("httpapi: connection options: %w", err)
		}
		if out.Options == nil {
			out.Options = map[string]any{}
		}
	}
	if err := viaJSON(c.Budgets, &out.Budgets); err != nil {
		return gen.AiConnection{}, err
	}
	return out, nil
}

func aiProbe(p ai.Probe) gen.AiProbe {
	out := gen.AiProbe{
		Id: p.ID, ModelId: p.ModelID, Role: gen.AiRole(p.Role), Outcome: gen.AiProbeOutcome(p.Outcome),
		LatencyMs: int32(p.LatencyMS), Error: p.Error, CreatedAt: p.CreatedAt, Checks: make([]gen.AiProbeCheck, 0, len(p.Checks)),
	}
	for _, c := range p.Checks {
		out.Checks = append(out.Checks, gen.AiProbeCheck{Name: c.Name, Ok: c.OK, Detail: optional(c.Detail)})
	}
	return out
}

func aiModel(m ai.Model) (gen.AiModel, error) {
	out := gen.AiModel{
		Id: m.ID, ConnectionId: m.ConnectionID, Name: m.Name, Roles: aiRoles(m.Roles), Family: m.Family,
		Adapters: map[string]string{}, ProfileSources: map[string]gen.AiModelProfileSources{},
		Missing: m.Missing, Failing: m.Failing, FailingError: optional(m.FailingError),
		Probes: make([]gen.AiProbe, 0, len(m.Probes)), CreatedAt: m.CreatedAt, UpdatedAt: m.UpdatedAt,
	}
	for r, a := range m.Adapters {
		out.Adapters[string(r)] = a
	}
	for path, source := range m.Sources {
		out.ProfileSources[path] = gen.AiModelProfileSources(source)
	}
	for _, p := range m.Probes {
		out.Probes = append(out.Probes, aiProbe(p))
	}
	if err := viaJSON(m.Profile, &out.Profile); err != nil {
		return gen.AiModel{}, err
	}
	if err := viaJSON(m.Manual, &out.ManualProfile); err != nil {
		return gen.AiModel{}, err
	}
	return out, nil
}

func aiDiscovered(d ai.Discovered) (gen.AiDiscoveredModel, error) {
	out := gen.AiDiscoveredModel{Name: d.Name, Family: d.Family, Registered: d.Registered, Roles: aiRoles(d.Roles)}
	if err := viaJSON(d.Profile, &out.Profile); err != nil {
		return gen.AiDiscoveredModel{}, err
	}
	return out, nil
}

func aiBinding(b ai.Binding) (gen.AiRoleBinding, error) {
	out := gen.AiRoleBinding{Role: gen.AiRole(b.Role), ModelId: b.ModelID, Concurrency: int32(b.Concurrency),
		Status: aiRoleStatus(b.Status), Uses: map[string]gen.AiUseSettings{}}
	if !b.UpdatedAt.IsZero() {
		t := b.UpdatedAt
		out.UpdatedAt = &t
	}
	if err := viaJSON(b.Uses, &out.Uses); err != nil {
		return gen.AiRoleBinding{}, err
	}
	return out, nil
}

func aiPreview(p ai.Preview) gen.AiRolePreview {
	out := gen.AiRolePreview{
		Role: gen.AiRole(p.Role), ModelId: p.ModelID, External: p.External, Provider: p.Provider,
		Sends:                     make([]gen.AiRolePreviewSends, 0, len(p.Sends)),
		NeedsExternalConfirmation: p.NeedsExternalConfirmation, NeedsEstimateConfirmation: p.NeedsEstimateConfirmation,
		Estimate: gen.AiEstimate{Calls: p.Estimate.Calls, Units: p.Estimate.Units, Unit: gen.AiEstimateUnit(p.Estimate.Unit),
			Cost: p.Estimate.Cost, ExceedsBudget: &p.Estimate.ExceedsBudget},
	}
	for _, s := range p.Sends {
		out.Sends = append(out.Sends, gen.AiRolePreviewSends(s))
	}
	return out
}

func aiUsage(r ai.UsageRow) gen.AiUsage {
	return gen.AiUsage{
		Day: openapi_types.Date{Time: r.Day}, ConnectionId: r.ConnectionID, ModelId: r.ModelID, Role: gen.AiRole(r.Role),
		Background: r.Background, Requests: r.Requests, InputTokens: r.InputTokens, OutputTokens: r.OutputTokens,
		AudioSeconds: r.AudioSeconds, Documents: r.Documents, EstimatedCost: r.EstimatedCost,
	}
}

// aiBudgetState leaves the limit out of an unlimited budget.
func aiBudgetState(b ai.BudgetState) gen.AiBudgetState {
	out := gen.AiBudgetState{ConnectionId: b.ConnectionID, Role: gen.AiRole(b.Role), Mode: gen.AiBudgetStateMode(b.Mode),
		Used: b.Used, Exhausted: b.Exhausted}
	if b.Mode != ai.BudgetUnlimited {
		limit := b.Limit
		out.Limit = &limit
	}
	return out
}

func aiSettings(s ai.Settings) gen.AiSettings {
	return gen.AiSettings{QueryUnderstanding: gen.AiSettingsQueryUnderstanding(s.QueryUnderstanding), QueryUnderstandingEffective: s.Effective}
}

// --- requests ---------------------------------------------------------------------------------------

// connectionInput is the input of a create (preset set) or an update (preset empty). An empty
// base_url or name is absent; an empty api_key keeps its meaning (remove the key).
func connectionInput(preset string, name, baseURL, apiKey *string, headers *map[string]string, options *map[string]any,
	maxConcurrency, rpm *int32, budgets *gen.AiBudgets, enabled, confirm *bool) (ai.ConnectionInput, error) {
	in := ai.ConnectionInput{
		Name: nonEmpty(name), Preset: preset, BaseURL: nonEmpty(baseURL), APIKey: apiKey, ExtraHeaders: headers,
		MaxConcurrency: intPtr(maxConcurrency), RequestsPerMinute: intPtr(rpm), Enabled: enabled,
		ConfirmExternal: confirm != nil && *confirm,
	}
	if options != nil {
		raw, err := json.Marshal(*options)
		if err != nil {
			return ai.ConnectionInput{}, fmt.Errorf("httpapi: options: %w", err)
		}
		in.Options = raw
	}
	if budgets != nil {
		in.Budgets = ai.Budgets{}
		if err := viaJSON(budgets, &in.Budgets); err != nil {
			return ai.ConnectionInput{}, apperr.Wrap(apperr.Invalid, "invalid_budget", "the budgets do not have the shape of budgets", err)
		}
	}
	return in, nil
}

// adaptersInput: a key that is not a role is Invalid, invalid_roles; the adapter names are the
// service's to check (invalid_adapter).
func adaptersInput(a *map[string]string) (map[ai.Role]string, error) {
	if a == nil {
		return nil, nil
	}
	out := make(map[ai.Role]string, len(*a))
	for _, k := range slices.Sorted(maps.Keys(*a)) {
		r, err := roleOf(k)
		if err != nil {
			return nil, err
		}
		out[r] = (*a)[k]
	}
	return out, nil
}

func rolesInput(roles []gen.AiRole) []ai.Role {
	out := make([]ai.Role, 0, len(roles))
	for _, r := range roles {
		out = append(out, ai.Role(r))
	}
	return out
}

func profileInput(p *gen.AiModelProfile) (*catalog.Profile, error) {
	if p == nil {
		return nil, nil
	}
	var out catalog.Profile
	if err := viaJSON(p, &out); err != nil {
		return nil, apperr.Wrap(apperr.Invalid, "invalid_profile", "the manual profile does not have the shape of a profile", err)
	}
	return &out, nil
}

func modelCreateInput(b gen.AiModelCreate) (ai.ModelInput, error) {
	adapters, err := adaptersInput(b.Adapters)
	if err != nil {
		return ai.ModelInput{}, err
	}
	manual, err := profileInput(b.ManualProfile)
	if err != nil {
		return ai.ModelInput{}, err
	}
	return ai.ModelInput{ConnectionID: b.ConnectionId, Name: b.Name, Roles: rolesInput(b.Roles), Adapters: adapters, Manual: manual}, nil
}

func modelUpdateInput(b gen.AiModelUpdate) (ai.ModelInput, error) {
	adapters, err := adaptersInput(b.Adapters)
	if err != nil {
		return ai.ModelInput{}, err
	}
	manual, err := profileInput(b.ManualProfile)
	if err != nil {
		return ai.ModelInput{}, err
	}
	in := ai.ModelInput{Adapters: adapters, Manual: manual}
	if b.Roles != nil {
		in.Roles = rolesInput(*b.Roles)
	}
	return in, nil
}

// bindInput: the use names are the service's to check (invalid_uses).
func bindInput(b gen.AiRoleBindingUpdate) (ai.BindInput, error) {
	in := ai.BindInput{ModelID: b.ModelId, Concurrency: intPtr(b.Concurrency),
		ConfirmExternal: b.ConfirmExternal != nil && *b.ConfirmExternal, ConfirmEstimate: b.ConfirmEstimate != nil && *b.ConfirmEstimate}
	if b.Uses != nil {
		in.Uses = map[ai.Use]ai.UseSettings{}
		if err := viaJSON(*b.Uses, &in.Uses); err != nil {
			return ai.BindInput{}, apperr.Wrap(apperr.Invalid, "invalid_uses", "the uses do not have the shape of use settings", err)
		}
	}
	return in, nil
}

// usageRange is the request's days: to defaults to today (UTC) and from to 29 days before to.
func usageRange(p gen.GetAiUsageParams, now time.Time) (from, to time.Time) {
	to = now.UTC()
	if p.To != nil {
		to = p.To.Time
	}
	from = to.AddDate(0, 0, -29)
	if p.From != nil {
		from = p.From.Time
	}
	return from, to
}
