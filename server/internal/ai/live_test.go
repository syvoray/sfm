//go:build live

// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/adapters"
	"github.com/syvoray/sfm/server/internal/secrets"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

// TestLive runs the capability tests against a real provider. It needs Docker (for Postgres) and:
//
//	SFM_LIVE_PRESET            preset id; the test is skipped without it
//	SFM_LIVE_BASE_URL          connection URL (default: the preset's)
//	SFM_LIVE_API_KEY           the key, when the provider needs one
//	SFM_LIVE_MODEL_<ROLE>      the model to test for CHAT, VISION, ASR, EMBED or RERANK (unset roles are skipped)
//	SFM_LIVE_ADAPTER_<ROLE>    optional adapter override for that role
func TestLive(t *testing.T) {
	preset := os.Getenv("SFM_LIVE_PRESET")
	if preset == "" {
		t.Skip("SFM_LIVE_PRESET is not set")
	}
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
	kr, _ := secrets.New(bytes.Repeat([]byte{7}, 32))
	svc, err := ai.New(ai.Config{External: "allow", HealthInterval: time.Hour},
		ai.Deps{Store: st, Keyring: kr, Protocols: adapters.New(), Logger: slog.New(slog.NewTextHandler(os.Stderr, nil))})
	if err != nil {
		t.Fatal(err)
	}
	in := ai.ConnectionInput{Name: ptr("live"), Preset: preset, ConfirmExternal: true, Budgets: allBudgets(ai.BudgetUnlimited)}
	if u := os.Getenv("SFM_LIVE_BASE_URL"); u != "" {
		in.BaseURL = &u
	}
	if k := os.Getenv("SFM_LIVE_API_KEY"); k != "" {
		in.APIKey = &k
	}
	c, err := svc.CreateConnection(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if found, err := svc.DiscoverModels(ctx, c.ID); err == nil {
		t.Logf("the provider lists %d models", len(found))
	}
	for _, role := range ai.Roles {
		name := os.Getenv("SFM_LIVE_MODEL_" + strings.ToUpper(string(role)))
		if name == "" {
			continue
		}
		t.Run(string(role), func(t *testing.T) {
			mi := ai.ModelInput{ConnectionID: c.ID, Name: name, Roles: []ai.Role{role}}
			if a := os.Getenv("SFM_LIVE_ADAPTER_" + strings.ToUpper(string(role))); a != "" {
				mi.Adapters = map[ai.Role]string{role: a}
			}
			m, err := svc.CreateModel(ctx, mi)
			if err != nil {
				t.Fatal(err)
			}
			p, err := svc.Probe(ctx, m.ID, role)
			if err != nil {
				t.Fatal(err)
			}
			for _, ch := range p.Checks {
				t.Logf("%s ok=%v %s", ch.Name, ch.OK, ch.Detail)
			}
			measured, _ := json.Marshal(p.Measured)
			t.Logf("%s in %d ms; measured %s", p.Outcome, p.LatencyMS, measured)
			if p.Outcome != ai.ProbePassed {
				t.Errorf("%s: %s", p.Outcome, p.Error)
			}
		})
	}
}
