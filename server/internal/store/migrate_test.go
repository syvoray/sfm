// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package store_test

import (
	"context"
	"sync"
	"testing"

	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

func TestMigrateAppliesAllAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)

	applied, err := store.Migrate(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	states, err := store.Status(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	if applied < 1 || applied != len(states) {
		t.Errorf("applied = %d, want all %d migrations", applied, len(states))
	}
	for _, s := range states {
		if !s.Applied {
			t.Errorf("%s is still pending", s.Name)
		}
	}
	if states[0].Version != 1 || states[0].Name != "00001_settings.sql" {
		t.Errorf("first migration = %+v", states[0])
	}
	if again, err := store.Migrate(ctx, dsn); err != nil || again != 0 {
		t.Errorf("second Migrate = (%d, %v), want (0, nil)", again, err)
	}
}

func TestStatusOnFreshDatabaseIsAllPending(t *testing.T) {
	states, err := store.Status(context.Background(), pgtest.NewDatabase(t))
	if err != nil {
		t.Fatal(err)
	}
	if len(states) < 1 || states[0].Applied {
		t.Errorf("states = %+v, want at least one pending migration", states)
	}
}

func TestMigrateConcurrentCallsApplyOnce(t *testing.T) {
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)

	var wg sync.WaitGroup
	results := make([]int, 2)
	errs := make([]error, 2)
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = store.Migrate(ctx, dsn)
		}()
	}
	wg.Wait()

	for i, err := range errs {
		if err != nil {
			t.Fatalf("Migrate #%d: %v", i, err)
		}
	}
	states, _ := store.Status(ctx, dsn)
	if total := results[0] + results[1]; total != len(states) {
		t.Errorf("migrations applied %d times in total, want %d", total, len(states))
	}
}
