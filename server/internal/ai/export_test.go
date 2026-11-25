// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/ai/catalog"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// Shortcuts for the tests of this package and of package ai_test. Every shortcut that writes reloads
// the snapshot as a write of its own: it publishes and releases like the administration does.

func reloadOwn(t testing.TB, s *Service) {
	t.Helper()
	if err := s.reload(context.Background(), true); err != nil {
		t.Fatal(err)
	}
}

// BindForTest writes the binding, with no checks.
func BindForTest(t testing.TB, s *Service, role Role, model uuid.UUID) {
	t.Helper()
	rr := s.snap.Load().roles[role]
	rr.Role, rr.ModelID = role, &model
	if rr.Concurrency == 0 {
		rr.Concurrency = 2
	}
	if err := setRole(context.Background(), s.store.Queries(), rr); err != nil {
		t.Fatal(err)
	}
	reloadOwn(t, s)
}

// ProbeForTest stores a probe with the current fingerprint.
func ProbeForTest(t testing.TB, s *Service, model uuid.UUID, role Role, outcome string) {
	t.Helper()
	ms := s.snap.Load().modelByID[model]
	if ms == nil {
		t.Fatalf("no model %s", model)
	}
	p := Probe{ID: uuid.Must(uuid.NewV7()), ModelID: model, Role: role, Outcome: outcome,
		Fingerprint: probeFingerprint(ms.conn.row, ms.row, role, ms.adapters[role])}
	if outcome != ProbePassed {
		p.Error = "test probe " + outcome
	}
	if _, err := insertProbe(context.Background(), s.store.Queries(), p); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond) // the next probe of the same model and role is newer
	reloadOwn(t, s)
}

// SetModelStateForTest marks a model missing from its listing and failing, or clears both.
func SetModelStateForTest(t testing.TB, s *Service, model uuid.UUID, missing, failing bool) {
	t.Helper()
	_, err := s.store.Pool().Exec(context.Background(), `UPDATE ai_models
		SET listed = listed OR $2,
		    missing_since = CASE WHEN $2 THEN coalesce(missing_since, now()) END,
		    down_since = CASE WHEN $3 THEN coalesce(down_since, now()) END,
		    down_error = CASE WHEN $3 THEN 'test failure' ELSE '' END
		WHERE id = $1`, model, missing, failing)
	if err != nil {
		t.Fatal(err)
	}
	reloadOwn(t, s)
}

// SetConnectionHealthForTest sets the health of a connection.
func SetConnectionHealthForTest(t testing.TB, s *Service, conn uuid.UUID, health string) {
	t.Helper()
	cs := s.snap.Load().connByID[conn]
	if cs == nil {
		t.Fatalf("no connection %s", conn)
	}
	if _, err := s.store.Queries().SetAIConnectionHealth(context.Background(),
		db.SetAIConnectionHealthParams{ID: conn, Health: health, HealthError: "", UpdatedAt: cs.row.UpdatedAt}); err != nil {
		t.Fatal(err)
	}
	reloadOwn(t, s)
}

// ReloadForTest reloads the snapshot as Run does.
func ReloadForTest(t testing.TB, s *Service) {
	t.Helper()
	if err := s.reload(context.Background(), false); err != nil {
		t.Fatal(err)
	}
}

// SetReloadIntervalForTest changes how often Run reloads; call it before Run.
func SetReloadIntervalForTest(s *Service, d time.Duration) {
	s.mu.Lock()
	s.reloadEvery = d
	s.mu.Unlock()
}

// SetRetryBaseForTest changes the first wait of the retries (Task 16 on).
func SetRetryBaseForTest(s *Service, d time.Duration) {
	s.mu.Lock()
	s.retryBase = d
	s.mu.Unlock()
}

// CheckConnectionWithStaleSnapshotForTest runs one health check of conn with the snapshot taken
// before change runs: a round that started before an administrator's edit.
func CheckConnectionWithStaleSnapshotForTest(t testing.TB, s *Service, conn uuid.UUID, change func()) {
	t.Helper()
	sn := s.snap.Load()
	cs := sn.connByID[conn]
	if cs == nil {
		t.Fatalf("no connection %s", conn)
	}
	change()
	s.checkConnection(context.Background(), sn, cs)
	reloadOwn(t, s)
}

// InsertProbeWithoutReloadForTest stores a probe with the current fingerprint and a measured profile,
// leaving the snapshot as it was: what another process's test writes meanwhile.
func InsertProbeWithoutReloadForTest(t testing.TB, s *Service, model uuid.UUID, role Role, measured catalog.Profile) {
	t.Helper()
	ms := s.snap.Load().modelByID[model]
	if ms == nil {
		t.Fatalf("no model %s", model)
	}
	p := Probe{ID: uuid.Must(uuid.NewV7()), ModelID: model, Role: role, Outcome: ProbePassed, Measured: measured,
		Fingerprint: probeFingerprint(ms.conn.row, ms.row, role, ms.adapters[role])}
	if _, err := insertProbe(context.Background(), s.store.Queries(), p); err != nil {
		t.Fatal(err)
	}
	time.Sleep(2 * time.Millisecond)
}

// ReloadOwnForTest reloads the snapshot as a write of this process does.
func ReloadOwnForTest(t testing.TB, s *Service) {
	t.Helper()
	reloadOwn(t, s)
}
