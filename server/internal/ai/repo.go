// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/ai/netguard"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// Connection is a connection as the API shows it. Secrets never live in this type.
type Connection struct {
	ID                uuid.UUID
	Name              string
	Preset            string
	BaseURL           string
	HasCredential     bool
	ExtraHeaderNames  []string
	Locality          netguard.Locality
	ExternalConfirmed bool
	Options           json.RawMessage // overrides of the preset's catalog.Settings
	MaxConcurrency    int
	RequestsPerMinute int // 0 = no limit
	Budgets           Budgets
	Enabled           bool
	Health            string // HealthUnknown | HealthUp | HealthDown
	HealthError       string
	HealthCheckedAt   *time.Time
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// The health of a connection.
const (
	HealthUnknown = "unknown"
	HealthUp      = "up"
	HealthDown    = "down"
)

// Budget is the daily budget of one role's background work on one connection (spec §9.6).
type Budget struct {
	Mode  string  `json:"mode"`            // BudgetUnlimited | BudgetUnits | BudgetCost
	Limit float64 `json:"limit,omitempty"` // per UTC day: the role's unit for units, US dollars for cost
}

// Budgets holds the budget of each role that has one.
type Budgets map[Role]Budget

// Budget modes.
const (
	BudgetUnlimited = "unlimited"
	BudgetUnits     = "units"
	BudgetCost      = "cost"
)

// UseSettings are the per-use settings of spec §9.8; zero values mean "the default of the use".
type UseSettings struct {
	Reasoning       string   `json:"reasoning,omitempty"` // off | low | medium | high
	Temperature     *float64 `json:"temperature,omitempty"`
	MaxOutputTokens int      `json:"max_output_tokens,omitempty"`
	TimeoutMS       int      `json:"timeout_ms,omitempty"`
}

// Check is one step of a capability test.
type Check struct {
	Name   string `json:"name"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail,omitempty"`
}

// Probe is the stored result of a capability test (spec §9.5).
type Probe struct {
	ID        uuid.UUID
	ModelID   uuid.UUID
	Role      Role
	Outcome   string // ProbePassed | ProbeFailed (answered, did not meet the test) | ProbeError (could not run)
	LatencyMS int
	Error     string // at most 500 bytes
	Checks    []Check
	Measured  catalog.Profile // what the test found: tier, verified context, dimension, cut-off
	// Fingerprint of what the result depends on (preset, URL, options, model name, adapter, manual
	// profile; Task 15). A probe whose fingerprint no longer matches is stale.
	Fingerprint string
	CreatedAt   time.Time
}

// Probe outcomes.
const (
	ProbePassed = "passed"
	ProbeFailed = "failed"
	ProbeError  = "error"
)

// maxProbeError is the longest Probe.Error stored, in bytes.
const maxProbeError = 500

type connRow struct {
	Connection
	credential   []byte // sealed; nil when there is none
	extraHeaders []byte // sealed JSON object; nil when there are none
}

type modelRow struct {
	ID, ConnectionID           uuid.UUID
	Name                       string
	Roles                      []Role
	Adapters                   map[Role]string // overrides of the preset's choice
	Discovered, Probed, Manual catalog.Profile
	Listed                     bool
	MissingSince, DownSince    *time.Time
	DownError                  string
	CreatedAt, UpdatedAt       time.Time
}

type roleRow struct {
	Role        Role
	ModelID     *uuid.UUID
	Concurrency int
	Uses        map[Use]UseSettings // overrides only
	UpdatedAt   time.Time
}

// state is everything a snapshot is built from.
type state struct {
	conns              []connRow
	models             []modelRow
	roles              []roleRow // always the five, in Roles order
	probes             []Probe   // the latest per (model, role)
	queryUnderstanding string    // auto | on | off; auto when unset
}

const (
	settingQueryUnderstanding = "ai.query_understanding" // JSON string
	settingBootstrap          = "ai.bootstrap"           // JSON {"applied_at": ...}; claimed once
)

// loadState reads every ai_* table and the AI settings.
func loadState(ctx context.Context, q *db.Queries) (state, error) {
	var s state
	conns, err := q.ListAIConnections(ctx)
	if err != nil {
		return state{}, fmt.Errorf("ai: list connections: %w", err)
	}
	for _, r := range conns {
		c, err := connFromDB(r)
		if err != nil {
			return state{}, err
		}
		s.conns = append(s.conns, c)
	}
	models, err := q.ListAIModels(ctx)
	if err != nil {
		return state{}, fmt.Errorf("ai: list models: %w", err)
	}
	for _, r := range models {
		m, err := modelFromDB(r)
		if err != nil {
			return state{}, err
		}
		s.models = append(s.models, m)
	}
	roles, err := q.ListAIRoles(ctx)
	if err != nil {
		return state{}, fmt.Errorf("ai: list roles: %w", err)
	}
	byRole := map[Role]roleRow{}
	for _, r := range roles {
		rr, err := roleFromDB(r)
		if err != nil {
			return state{}, err
		}
		byRole[rr.Role] = rr
	}
	for _, role := range Roles {
		rr, ok := byRole[role]
		if !ok {
			return state{}, fmt.Errorf("ai: role %s is missing from ai_roles", role)
		}
		s.roles = append(s.roles, rr)
	}
	probes, err := q.LatestAIProbes(ctx)
	if err != nil {
		return state{}, fmt.Errorf("ai: list probes: %w", err)
	}
	for _, r := range probes {
		p, err := probeFromDB(r)
		if err != nil {
			return state{}, err
		}
		s.probes = append(s.probes, p)
	}
	if s.queryUnderstanding, err = queryUnderstanding(ctx, q); err != nil {
		return state{}, err
	}
	return s, nil
}

// queryUnderstanding reads the setting; unset, or a value other than on and off, is auto.
func queryUnderstanding(ctx context.Context, q *db.Queries) (string, error) {
	raw, err := q.GetSetting(ctx, settingQueryUnderstanding)
	if errors.Is(err, pgx.ErrNoRows) {
		return "auto", nil
	}
	if err != nil {
		return "", fmt.Errorf("ai: read setting %s: %w", settingQueryUnderstanding, err)
	}
	var v string
	if json.Unmarshal(raw, &v) != nil || (v != "on" && v != "off") {
		return "auto", nil
	}
	return v, nil
}

func insertConnection(ctx context.Context, q *db.Queries, c connRow) (connRow, error) {
	options, budgets, err := connDocs(c)
	if err != nil {
		return connRow{}, err
	}
	r, err := q.InsertAIConnection(ctx, db.InsertAIConnectionParams{
		ID: c.ID, Name: c.Name, Preset: c.Preset, BaseUrl: c.BaseURL,
		Credential: nilIfEmpty(c.credential), ExtraHeaders: nilIfEmpty(c.extraHeaders),
		ExtraHeaderNames: nonNilStrings(c.ExtraHeaderNames), Locality: string(c.Locality),
		ExternalConfirmed: c.ExternalConfirmed, Options: options, MaxConcurrency: int32(c.MaxConcurrency),
		RequestsPerMinute: int32(c.RequestsPerMinute), Budgets: budgets, Enabled: c.Enabled,
	})
	if err != nil {
		return connRow{}, fmt.Errorf("ai: insert connection: %w", err)
	}
	return connFromDB(r)
}

func updateConnection(ctx context.Context, q *db.Queries, c connRow) (connRow, error) {
	options, budgets, err := connDocs(c)
	if err != nil {
		return connRow{}, err
	}
	r, err := q.UpdateAIConnection(ctx, db.UpdateAIConnectionParams{
		ID: c.ID, Name: c.Name, BaseUrl: c.BaseURL,
		Credential: nilIfEmpty(c.credential), ExtraHeaders: nilIfEmpty(c.extraHeaders),
		ExtraHeaderNames: nonNilStrings(c.ExtraHeaderNames), Locality: string(c.Locality),
		ExternalConfirmed: c.ExternalConfirmed, Options: options, MaxConcurrency: int32(c.MaxConcurrency),
		RequestsPerMinute: int32(c.RequestsPerMinute), Budgets: budgets, Enabled: c.Enabled,
	})
	if err != nil {
		return connRow{}, fmt.Errorf("ai: update connection: %w", err)
	}
	return connFromDB(r)
}

// connDocs returns the jsonb documents of c.
func connDocs(c connRow) (options, budgets []byte, err error) {
	options = []byte(c.Options)
	if len(options) == 0 {
		options = []byte("{}")
	} else if !json.Valid(options) {
		return nil, nil, errors.New("ai: the connection options are not JSON")
	}
	if budgets, err = document(c.Budgets); err != nil {
		return nil, nil, fmt.Errorf("ai: connection budgets: %w", err)
	}
	return options, budgets, nil
}

func connFromDB(r db.AiConnection) (connRow, error) {
	var budgets Budgets
	if err := readDocument(r.Budgets, &budgets); err != nil {
		return connRow{}, fmt.Errorf("ai: connection %s: budgets: %w", r.ID, err)
	}
	return connRow{
		Connection: Connection{
			ID: r.ID, Name: r.Name, Preset: r.Preset, BaseURL: r.BaseUrl,
			HasCredential: len(r.Credential) > 0, ExtraHeaderNames: nonNilStrings(r.ExtraHeaderNames),
			Locality: netguard.Locality(r.Locality), ExternalConfirmed: r.ExternalConfirmed,
			Options: json.RawMessage(r.Options), MaxConcurrency: int(r.MaxConcurrency),
			RequestsPerMinute: int(r.RequestsPerMinute), Budgets: budgets, Enabled: r.Enabled,
			Health: r.Health, HealthError: r.HealthError, HealthCheckedAt: r.HealthCheckedAt,
			CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
		},
		credential:   nilIfEmpty(r.Credential),
		extraHeaders: nilIfEmpty(r.ExtraHeaders),
	}, nil
}

func insertModel(ctx context.Context, q *db.Queries, m modelRow) (modelRow, error) {
	adapters, err := document(m.Adapters)
	if err != nil {
		return modelRow{}, fmt.Errorf("ai: model adapters: %w", err)
	}
	discovered, err := document(m.Discovered)
	if err != nil {
		return modelRow{}, fmt.Errorf("ai: discovered profile: %w", err)
	}
	manual, err := document(m.Manual)
	if err != nil {
		return modelRow{}, fmt.Errorf("ai: manual profile: %w", err)
	}
	r, err := q.InsertAIModel(ctx, db.InsertAIModelParams{
		ID: m.ID, ConnectionID: m.ConnectionID, Name: m.Name, Roles: roleStrings(m.Roles),
		Adapters: adapters, ProfileDiscovered: discovered, ProfileManual: manual, Listed: m.Listed,
	})
	if err != nil {
		return modelRow{}, fmt.Errorf("ai: insert model: %w", err)
	}
	return modelFromDB(r)
}

// updateModel writes what the admin edits: roles, adapters and the manual profile.
func updateModel(ctx context.Context, q *db.Queries, m modelRow) (modelRow, error) {
	adapters, err := document(m.Adapters)
	if err != nil {
		return modelRow{}, fmt.Errorf("ai: model adapters: %w", err)
	}
	manual, err := document(m.Manual)
	if err != nil {
		return modelRow{}, fmt.Errorf("ai: manual profile: %w", err)
	}
	r, err := q.UpdateAIModel(ctx, db.UpdateAIModelParams{
		ID: m.ID, Roles: roleStrings(m.Roles), Adapters: adapters, ProfileManual: manual,
	})
	if err != nil {
		return modelRow{}, fmt.Errorf("ai: update model: %w", err)
	}
	return modelFromDB(r)
}

func modelFromDB(r db.AiModel) (modelRow, error) {
	m := modelRow{
		ID: r.ID, ConnectionID: r.ConnectionID, Name: r.Name, Listed: r.Listed,
		MissingSince: r.MissingSince, DownSince: r.DownSince, DownError: r.DownError,
		CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
	for _, s := range r.Roles {
		m.Roles = append(m.Roles, Role(s))
	}
	for name, doc := range map[string]struct {
		raw []byte
		dst any
	}{
		"adapters": {r.Adapters, &m.Adapters}, "profile_discovered": {r.ProfileDiscovered, &m.Discovered},
		"profile_probed": {r.ProfileProbed, &m.Probed}, "profile_manual": {r.ProfileManual, &m.Manual},
	} {
		if err := readDocument(doc.raw, doc.dst); err != nil {
			return modelRow{}, fmt.Errorf("ai: model %s: %s: %w", r.ID, name, err)
		}
	}
	return m, nil
}

func setRole(ctx context.Context, q *db.Queries, r roleRow) error {
	uses, err := document(r.Uses)
	if err != nil {
		return fmt.Errorf("ai: role uses: %w", err)
	}
	if _, err := q.SetAIRole(ctx, db.SetAIRoleParams{
		Role: string(r.Role), ModelID: r.ModelID, Concurrency: int32(r.Concurrency), Uses: uses,
	}); err != nil {
		return fmt.Errorf("ai: set role %s: %w", r.Role, err)
	}
	return nil
}

func roleFromDB(r db.AiRole) (roleRow, error) {
	rr := roleRow{Role: Role(r.Role), ModelID: r.ModelID, Concurrency: int(r.Concurrency), UpdatedAt: r.UpdatedAt}
	if err := readDocument(r.Uses, &rr.Uses); err != nil {
		return roleRow{}, fmt.Errorf("ai: role %s: uses: %w", r.Role, err)
	}
	return rr, nil
}

// probeDetails is the details column of ai_probes.
type probeDetails struct {
	Checks      []Check         `json:"checks"`
	Measured    catalog.Profile `json:"measured"`
	Fingerprint string          `json:"fingerprint"`
}

// insertProbe stores p; Error is cut to 500 bytes on a character boundary.
func insertProbe(ctx context.Context, q *db.Queries, p Probe) (Probe, error) {
	checks := p.Checks
	if checks == nil {
		checks = []Check{}
	}
	details, err := json.Marshal(probeDetails{Checks: checks, Measured: p.Measured, Fingerprint: p.Fingerprint})
	if err != nil {
		return Probe{}, fmt.Errorf("ai: probe details: %w", err)
	}
	r, err := q.InsertAIProbe(ctx, db.InsertAIProbeParams{
		ID: p.ID, ModelID: p.ModelID, Role: string(p.Role), Outcome: p.Outcome, LatencyMs: int32(p.LatencyMS),
		Error: cutUTF8(p.Error, maxProbeError), Details: details,
	})
	if err != nil {
		return Probe{}, fmt.Errorf("ai: insert probe: %w", err)
	}
	return probeFromDB(r)
}

func probeFromDB(r db.AiProbe) (Probe, error) {
	var d probeDetails
	if err := readDocument(r.Details, &d); err != nil {
		return Probe{}, fmt.Errorf("ai: probe %s: details: %w", r.ID, err)
	}
	return Probe{
		ID: r.ID, ModelID: r.ModelID, Role: Role(r.Role), Outcome: r.Outcome, LatencyMS: int(r.LatencyMs),
		Error: r.Error, Checks: d.Checks, Measured: d.Measured, Fingerprint: d.Fingerprint, CreatedAt: r.CreatedAt,
	}, nil
}

// document is v as a jsonb document; nothing (a nil map) is {}.
func document(v any) ([]byte, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	if string(b) == "null" {
		return []byte("{}"), nil
	}
	return b, nil
}

// readDocument decodes a jsonb document into dst; an empty column leaves dst as it is.
func readDocument(raw []byte, dst any) error {
	if len(raw) == 0 {
		return nil
	}
	return json.Unmarshal(raw, dst)
}

func roleStrings(roles []Role) []string {
	out := make([]string, len(roles))
	for i, r := range roles {
		out[i] = string(r)
	}
	return out
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func nilIfEmpty(b []byte) []byte {
	if len(b) == 0 {
		return nil
	}
	return b
}

// cutUTF8 returns s cut to at most n bytes without splitting a character.
func cutUTF8(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}
