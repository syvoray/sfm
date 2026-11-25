// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package jobs_test

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/jobs"
)

func TestStatsCountsByKindAndState(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	c := rawConn(t, dsn)
	ctx := context.Background()
	set := func(id uuid.UUID, sql string) {
		if _, err := c.Exec(ctx, "UPDATE jobs SET "+sql+" WHERE id = $1", id); err != nil {
			t.Fatal(err)
		}
	}
	set(enqueue(t, q, jobs.EnqueueParams{Kind: "a"}), "run_at = now() - interval '90 seconds'")
	enqueue(t, q, jobs.EnqueueParams{Kind: "a"})
	enqueue(t, q, jobs.EnqueueParams{Kind: "a", RunAt: time.Now().Add(time.Hour)})
	set(enqueue(t, q, jobs.EnqueueParams{Kind: "b"}), "state = 'parked', park_reason = 'model:vision'")
	set(enqueue(t, q, jobs.EnqueueParams{Kind: "c"}), "state = 'done', finished_at = now()")
	set(enqueue(t, q, jobs.EnqueueParams{Kind: "d"}), "state = 'failed', finished_at = now()")
	set(enqueue(t, q, jobs.EnqueueParams{Kind: "e"}), "state = 'running', locked_by = 'w', locked_at = now()")

	s, err := q.Stats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Kinds) != 5 || s.Kinds[0].Kind != "a" {
		t.Fatalf("kinds = %+v", s.Kinds)
	}
	if age := s.Kinds[0].OldestQueued; age < 89*time.Second || age > 120*time.Second || s.OldestQueued != age {
		t.Errorf("oldest queued: kind a %v, overall %v; want about 90s", age, s.OldestQueued)
	}
	for i := range s.Kinds {
		s.Kinds[i].OldestQueued = 0
	}
	wantKinds := []jobs.KindStats{
		{Kind: "a", Queued: 3}, {Kind: "b", Parked: 1}, {Kind: "c", Done: 1}, {Kind: "d", Failed: 1}, {Kind: "e", Running: 1},
	}
	if !reflect.DeepEqual(s.Kinds, wantKinds) {
		t.Errorf("kinds = %+v\nwant    %+v", s.Kinds, wantKinds)
	}
	if want := []jobs.ParkedReason{{Reason: "model:vision", Jobs: 1}}; !reflect.DeepEqual(s.Parked, want) {
		t.Errorf("parked = %+v", s.Parked)
	}
}
