// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package store_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

func openMigrated(t *testing.T) (*store.Store, string) {
	t.Helper()
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)
	if _, err := store.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	s, err := store.Open(ctx, dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, dsn
}

func TestOpenFailsWithClearErrorWhenUnreachable(t *testing.T) {
	start := time.Now()
	_, err := store.Open(context.Background(), "postgres://sfm:hunter2@127.0.0.1:1/sfm?sslmode=disable", 2*time.Second)
	elapsed := time.Since(start)
	if err == nil {
		t.Fatal("want an error for an unreachable database")
	}
	if strings.Contains(err.Error(), "hunter2") {
		t.Errorf("error leaks the password: %v", err)
	}
	if elapsed < 1500*time.Millisecond || elapsed > 8*time.Second {
		t.Errorf("gave up after %v, want about the 2s connect timeout", elapsed)
	}
}

func TestReadyReflectsDatabaseState(t *testing.T) {
	s, _ := openMigrated(t)
	if err := s.Ready(context.Background()); err != nil {
		t.Errorf("Ready on a live database: %v", err)
	}
	s.Close()
	if err := s.Ready(context.Background()); err == nil {
		t.Error("Ready after Close must fail")
	}
}
