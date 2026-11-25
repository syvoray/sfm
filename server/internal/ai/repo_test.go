// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/ai/netguard"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

func testQueries(t *testing.T) *db.Queries {
	t.Helper()
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)
	if _, err := store.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	return st.Queries()
}

func newConn(name string) connRow {
	return connRow{
		Connection: Connection{
			ID: uuid.Must(uuid.NewV7()), Name: name, Preset: "vllm", BaseURL: "http://10.0.0.5:8000/v1",
			ExtraHeaderNames: []string{"X-Tenant"}, Locality: netguard.Local, Options: json.RawMessage(`{"rerank":{"path":"/v2/rerank"}}`),
			MaxConcurrency: 4, Budgets: Budgets{RoleChat: {Mode: BudgetUnits, Limit: 1e6}}, Enabled: true,
		},
		credential: []byte("sealed-key"), extraHeaders: []byte("sealed-headers"),
	}
}

func newModel(t *testing.T, q *db.Queries, connID uuid.UUID, name string, roles ...Role) modelRow {
	t.Helper()
	m, err := insertModel(context.Background(), q, modelRow{ID: uuid.Must(uuid.NewV7()), ConnectionID: connID, Name: name, Roles: roles})
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestRolesAreSeeded(t *testing.T) {
	s, err := loadState(context.Background(), testQueries(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(s.roles) != 5 {
		t.Fatalf("roles = %+v", s.roles)
	}
	for i, r := range s.roles {
		if r.Role != Roles[i] || r.ModelID != nil || r.Concurrency != 2 {
			t.Errorf("role %d = %+v", i, r)
		}
	}
	if s.queryUnderstanding != "auto" {
		t.Errorf("queryUnderstanding = %q, want auto", s.queryUnderstanding)
	}
}

func TestConnectionRoundTrip(t *testing.T) {
	ctx, q := context.Background(), testQueries(t)
	in := newConn("vLLM on the GPU box")
	if _, err := insertConnection(ctx, q, in); err != nil {
		t.Fatal(err)
	}
	s, _ := loadState(ctx, q)
	got := s.conns[0]
	if !got.HasCredential || string(got.credential) != "sealed-key" || string(got.extraHeaders) != "sealed-headers" ||
		got.Health != HealthUnknown || got.Budgets[RoleChat].Limit != 1e6 ||
		!slices.Equal(got.ExtraHeaderNames, []string{"X-Tenant"}) || got.Locality != netguard.Local {
		t.Errorf("got %+v", got)
	}
	var opts map[string]any
	if err := json.Unmarshal(got.Options, &opts); err != nil || opts["rerank"] == nil {
		t.Errorf("options = %s", got.Options)
	}
	if _, err := insertConnection(ctx, q, newConn("VLLM ON THE GPU BOX")); err == nil {
		t.Error("connection names must be unique without case")
	}
}

func TestModelRolesAreChecked(t *testing.T) {
	ctx, q := context.Background(), testQueries(t)
	c, _ := insertConnection(ctx, q, newConn("c"))
	for _, roles := range [][]Role{{}, {"chat", "tts"}} {
		if _, err := insertModel(ctx, q, modelRow{ID: uuid.Must(uuid.NewV7()), ConnectionID: c.ID, Name: "m", Roles: roles}); err == nil {
			t.Errorf("roles %v were accepted", roles)
		}
	}
}

func TestBoundModelCannotBeDeleted(t *testing.T) {
	ctx, q := context.Background(), testQueries(t)
	c, _ := insertConnection(ctx, q, newConn("c"))
	m := newModel(t, q, c.ID, "qwen", RoleChat)
	if err := setRole(ctx, q, roleRow{Role: RoleChat, ModelID: &m.ID, Concurrency: 2}); err != nil {
		t.Fatal(err)
	}
	if n, _ := q.CountAIRolesForModel(ctx, m.ID); n != 1 {
		t.Errorf("CountAIRolesForModel = %d", n)
	}
	if _, err := q.DeleteAIModel(ctx, m.ID); err == nil {
		t.Error("deleting a bound model must fail")
	}
	if _, err := q.DeleteAIConnection(ctx, c.ID); err == nil {
		t.Error("deleting the connection of a bound model must fail")
	}
}

func TestSetModelListedTracksDisappearance(t *testing.T) {
	ctx, q := context.Background(), testQueries(t)
	c, _ := insertConnection(ctx, q, newConn("c"))
	m := newModel(t, q, c.ID, "qwen", RoleChat)
	steps := []struct {
		present     bool
		rows        int64
		wantMissing bool
	}{
		{true, 1, false}, // first listing
		{true, 0, false}, // nothing to change
		{false, 1, true}, // vanished from the listing
		{false, 0, true}, // still gone: the first time is kept
		{true, 1, false}, // back
	}
	for i, s := range steps {
		n, err := q.SetAIModelListed(ctx, db.SetAIModelListedParams{ID: m.ID, Present: s.present})
		if err != nil || n != s.rows {
			t.Fatalf("step %d: rows = %d, err = %v; want %d", i, n, err, s.rows)
		}
		got, _ := q.GetAIModel(ctx, m.ID)
		if (got.MissingSince != nil) != s.wantMissing || !got.Listed {
			t.Errorf("step %d: listed %v, missing_since %+v", i, got.Listed, got.MissingSince)
		}
	}
	never := newModel(t, q, c.ID, "typed-by-hand", RoleEmbed)
	if n, _ := q.SetAIModelListed(ctx, db.SetAIModelListedParams{ID: never.ID, Present: false}); n != 0 {
		t.Error("a model that was never listed is not missing")
	}
}

func TestModelDownKeepsTheFirstFailureAndClearsPerModel(t *testing.T) {
	ctx, q := context.Background(), testQueries(t)
	c, _ := insertConnection(ctx, q, newConn("c"))
	m := newModel(t, q, c.ID, "qwen", RoleChat)
	other := newModel(t, q, c.ID, "bge", RoleEmbed)
	_ = q.SetAIModelDown(ctx, db.SetAIModelDownParams{ID: m.ID, DownError: "HTTP 503"})
	_ = q.SetAIModelDown(ctx, db.SetAIModelDownParams{ID: other.ID, DownError: "HTTP 500"})
	first, _ := q.GetAIModel(ctx, m.ID)
	_ = q.SetAIModelDown(ctx, db.SetAIModelDownParams{ID: m.ID, DownError: "HTTP 502"})
	second, _ := q.GetAIModel(ctx, m.ID)
	if first.DownSince == nil || second.DownSince == nil || !second.DownSince.Equal(*first.DownSince) || second.DownError != "HTTP 502" {
		t.Errorf("down_since must keep the first failure: %+v then %+v", first.DownSince, second.DownSince)
	}
	for i, want := range []int64{1, 0} {
		if n, _ := q.ClearAIModelDown(ctx, m.ID); n != want {
			t.Errorf("clear %d: %d rows, want %d", i, n, want)
		}
	}
	if still, _ := q.GetAIModel(ctx, other.ID); still.DownSince == nil {
		t.Error("clearing one model cleared another")
	}
}

func TestLatestProbesPicksTheNewestPerModelAndRole(t *testing.T) {
	ctx, q := context.Background(), testQueries(t)
	c, _ := insertConnection(ctx, q, newConn("c"))
	m := newModel(t, q, c.ID, "qwen", RoleChat, RoleVision)
	for _, p := range []Probe{
		{Role: RoleChat, Outcome: ProbeFailed, Error: "old"},
		{Role: RoleChat, Outcome: ProbePassed, Checks: []Check{{Name: "json_schema", OK: true}}},
		{Role: RoleVision, Outcome: ProbeError, Error: "connection refused"},
	} {
		p.ID, p.ModelID = uuid.Must(uuid.NewV7()), m.ID
		if _, err := insertProbe(ctx, q, p); err != nil {
			t.Fatal(err)
		}
		time.Sleep(2 * time.Millisecond)
	}
	s, _ := loadState(ctx, q)
	got := map[Role]Probe{}
	for _, p := range s.probes {
		got[p.Role] = p
	}
	if len(s.probes) != 2 || got[RoleChat].Outcome != ProbePassed || got[RoleVision].Error != "connection refused" ||
		len(got[RoleChat].Checks) != 1 {
		t.Errorf("latest = %+v", s.probes)
	}
}

func TestUsageUpsertAccumulates(t *testing.T) {
	ctx, q := context.Background(), testQueries(t)
	c, _ := insertConnection(ctx, q, newConn("c"))
	m := newModel(t, q, c.ID, "qwen", RoleChat)
	day := pgtype.Date{Time: time.Date(2026, 11, 22, 0, 0, 0, 0, time.UTC), Valid: true}
	add := func(background bool, in, out int64, cost float64) {
		if err := q.AddAIUsage(ctx, db.AddAIUsageParams{Day: day, ConnectionID: c.ID, ModelID: m.ID, Role: "chat",
			Background: background, Requests: 1, InputTokens: in, OutputTokens: out, EstimatedCost: cost}); err != nil {
			t.Fatal(err)
		}
	}
	add(true, 100, 10, 0.5)
	add(true, 200, 20, 0.25)
	add(false, 1000, 100, 9)
	sums, _ := q.SumAIBackgroundUsage(ctx, day)
	if len(sums) != 1 || sums[0].Tokens != 330 || sums[0].EstimatedCost != 0.75 {
		t.Errorf("background sums = %+v", sums)
	}
	rows, _ := q.ListAIUsage(ctx, db.ListAIUsageParams{FromDay: day, ToDay: day})
	if len(rows) != 2 || rows[0].Requests+rows[1].Requests != 3 {
		t.Errorf("rows = %+v", rows)
	}
}

func TestClaimSettingOnce(t *testing.T) {
	ctx, q := context.Background(), testQueries(t)
	for i, want := range []int64{1, 0} {
		n, err := q.ClaimAISetting(ctx, db.ClaimAISettingParams{Key: settingBootstrap, Value: []byte(`{"applied_at":"2026-11-22T00:00:00Z"}`)})
		if err != nil || n != want {
			t.Errorf("claim %d = %d, %v; want %d", i, n, err, want)
		}
	}
}

func TestUpdatesRoundTrip(t *testing.T) {
	ctx, q := context.Background(), testQueries(t)
	c, err := insertConnection(ctx, q, newConn("c"))
	if err != nil {
		t.Fatal(err)
	}
	c.Name, c.Options, c.credential, c.extraHeaders, c.ExtraHeaderNames = "renamed", nil, nil, nil, nil
	c.Locality, c.ExternalConfirmed, c.Budgets = netguard.External, true, nil
	got, err := updateConnection(ctx, q, c)
	if err != nil {
		t.Fatal(err)
	}
	if got.Name != "renamed" || got.HasCredential || got.credential != nil || got.extraHeaders != nil ||
		string(got.Options) != "{}" || len(got.Budgets) != 0 || got.ExtraHeaderNames == nil ||
		got.Locality != netguard.External || !got.ExternalConfirmed || !got.UpdatedAt.After(got.CreatedAt) {
		t.Errorf("updated = %+v", got)
	}
	m := newModel(t, q, c.ID, "qwen", RoleChat)
	m.Roles = []Role{RoleChat, RoleVision}
	m.Adapters = map[Role]string{RoleVision: "anthropic"}
	m.Manual = catalog.Profile{Chat: &catalog.ChatProfile{ContextTokens: ptrTo(8192)}}
	um, err := updateModel(ctx, q, m)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(um.Roles, m.Roles) || um.Adapters[RoleVision] != "anthropic" || *um.Manual.Chat.ContextTokens != 8192 {
		t.Errorf("model = %+v", um)
	}
	temp := 0.2
	uses := map[Use]UseSettings{UseAnalyze: {Reasoning: "low", Temperature: &temp, TimeoutMS: 5000}}
	if err := setRole(ctx, q, roleRow{Role: RoleVision, ModelID: &m.ID, Concurrency: 3, Uses: uses}); err != nil {
		t.Fatal(err)
	}
	s, err := loadState(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	vision := s.roles[1]
	if vision.Role != RoleVision || *vision.ModelID != m.ID || vision.Concurrency != 3 ||
		vision.Uses[UseAnalyze].Reasoning != "low" || *vision.Uses[UseAnalyze].Temperature != 0.2 {
		t.Errorf("vision = %+v", vision)
	}
}

func TestProbeErrorIsCutOnACharacterBoundary(t *testing.T) {
	ctx, q := context.Background(), testQueries(t)
	c, _ := insertConnection(ctx, q, newConn("c"))
	m := newModel(t, q, c.ID, "qwen", RoleChat)
	long := strings.Repeat("a", 499) + "ção" + strings.Repeat("b", 100)
	p, err := insertProbe(ctx, q, Probe{ID: uuid.Must(uuid.NewV7()), ModelID: m.ID, Role: RoleChat, Outcome: ProbeError, Error: long})
	if err != nil {
		t.Fatal(err)
	}
	if p.Error != strings.Repeat("a", 499) || p.Checks == nil {
		t.Errorf("error = %d bytes %q..., checks %v", len(p.Error), p.Error[len(p.Error)-3:], p.Checks)
	}
}

func TestQueryUnderstandingSetting(t *testing.T) {
	ctx, q := context.Background(), testQueries(t)
	for value, want := range map[string]string{`"on"`: "on", `"off"`: "off", `"auto"`: "auto", `"sometimes"`: "auto", `3`: "auto"} {
		if err := q.UpsertAISetting(ctx, db.UpsertAISettingParams{Key: settingQueryUnderstanding, Value: []byte(value)}); err != nil {
			t.Fatal(err)
		}
		if s, err := loadState(ctx, q); err != nil || s.queryUnderstanding != want {
			t.Errorf("%s: queryUnderstanding = %q, %v; want %q", value, s.queryUnderstanding, err, want)
		}
	}
}
