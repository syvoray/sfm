// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package store_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/store"
)

func TestEnsureInstanceIDIsStable(t *testing.T) {
	ctx := context.Background()
	s, dsn := openMigrated(t)

	first, err := s.EnsureInstanceID(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if first.Version() != 7 {
		t.Errorf("instance id %s is not a UUIDv7", first)
	}
	if second, _ := s.EnsureInstanceID(ctx); second != first {
		t.Errorf("second call = %s, want %s", second, first)
	}

	other, err := store.Open(ctx, dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if got, _ := other.EnsureInstanceID(ctx); got != first {
		t.Errorf("another connection sees %s, want %s", got, first)
	}
}

func TestEnsureInstanceIDConcurrent(t *testing.T) {
	ctx := context.Background()
	s, _ := openMigrated(t)

	ids := make([]uuid.UUID, 8)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ids[i], _ = s.EnsureInstanceID(ctx)
		}()
	}
	wg.Wait()
	for _, id := range ids {
		if id == uuid.Nil || id != ids[0] {
			t.Fatalf("concurrent callers disagree: %v", ids)
		}
	}
}
