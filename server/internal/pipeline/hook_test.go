// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/store/db"
)

func TestNewVersionHookStartsRunAndEnqueuesProbe(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	n, v := e.w.PutFile(t, ctx, e.w.Root.ID, "a.txt", []byte("hello"))
	run, ok, err := e.runs.Get(ctx, v.ID)
	if err != nil || !ok {
		t.Fatalf("Get = %v, %v", ok, err)
	}
	if run.NodeID != n.ID || run.VersionID != v.ID || run.Status != "processing" ||
		len(run.Stages) != 1 || run.Stages["probe"].State != pipeline.Pending || run.Stages["probe"].UpdatedAt.IsZero() {
		t.Errorf("run = %+v", run)
	}
	jobsFor := probeJobs(t, e.w.DSN, v.ID)
	if len(jobsFor) != 1 || jobsFor[0].State != "queued" || jobsFor[0].Priority != jobs.PriorityNormal ||
		jobsFor[0].NodeID == nil || *jobsFor[0].NodeID != n.ID {
		t.Fatalf("probe jobs = %+v", jobsFor)
	}
	var p pipeline.ProbePayload
	if err := json.Unmarshal(jobsFor[0].Payload, &p); err != nil || p.NodeID != n.ID || p.VersionID != v.ID {
		t.Errorf("payload = %s, %v", jobsFor[0].Payload, err)
	}
}

func TestNewVersionHookUsesContextPriority(t *testing.T) {
	e := newEnv(t, true)
	ctx := jobs.WithPriority(context.Background(), jobs.PriorityBackfill)
	_, v := e.w.PutFile(t, ctx, e.w.Root.ID, "imported.txt", []byte("from an import"))
	if j := probeJobs(t, e.w.DSN, v.ID); len(j) != 1 || j[0].Priority != jobs.PriorityBackfill {
		t.Errorf("probe jobs = %+v, want one at backfill priority", j)
	}
}

func TestRestoredVersionIsProbedAgainOnlyWhenNeeded(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	n, v := e.w.PutFile(t, ctx, e.w.Root.ID, "a.txt", []byte("hello"))
	c := rawConn(t, e.w.DSN)
	if _, err := c.Exec(ctx, "UPDATE jobs SET state = 'done' WHERE kind = 'probe' AND unique_key = $1", v.ID.String()); err != nil {
		t.Fatal(err)
	}
	hook := e.runs.NewVersionHook(e.q)
	runHook := func() {
		if err := e.w.Store.InTx(ctx, func(tx pgx.Tx, _ *db.Queries) error { return hook(ctx, tx, n, v) }); err != nil {
			t.Fatal(err)
		}
	}
	queued := func() (k int) {
		for _, j := range probeJobs(t, e.w.DSN, v.ID) {
			if j.State == "queued" {
				k++
			}
		}
		return k
	}
	if err := e.runs.SetStage(ctx, v.ID, pipeline.StageProbe, pipeline.Done, ""); err != nil {
		t.Fatal(err)
	}
	runHook()
	if queued() != 0 {
		t.Error("a version whose probe is done must not be probed again")
	}
	if err := e.runs.SetStage(ctx, v.ID, pipeline.StageProbe, pipeline.Failed, "boom"); err != nil {
		t.Fatal(err)
	}
	runHook()
	run, _, _ := e.runs.Get(ctx, v.ID)
	if queued() != 1 || run.Stages["probe"].State != pipeline.Pending {
		t.Errorf("queued = %d, probe stage = %+v; want a new probe", queued(), run.Stages["probe"])
	}
}

func TestBackfillStartsRunsForVersionsWithoutOne(t *testing.T) {
	e := newEnv(t, false)
	ctx := context.Background()
	_, a := e.w.PutFile(t, ctx, e.w.Root.ID, "old-1.txt", []byte("1"))
	_, b := e.w.PutFile(t, ctx, e.w.Root.ID, "old-2.txt", []byte("2"))
	trashed, c := e.w.PutFile(t, ctx, e.w.Root.ID, "gone.txt", []byte("3"))
	if _, err := rawConn(t, e.w.DSN).Exec(ctx, "UPDATE nodes SET trashed_at = now(), trash_root_id = id WHERE id = $1", trashed.ID); err != nil {
		t.Fatal(err)
	}
	started, err := e.runs.Backfill(ctx, e.q, 10)
	if err != nil || started != 2 {
		t.Fatalf("Backfill = %d, %v; want 2", started, err)
	}
	for _, v := range []files.Version{a, b} {
		if j := probeJobs(t, e.w.DSN, v.ID); len(j) != 1 || j[0].Priority != jobs.PriorityBackfill {
			t.Errorf("version %s: probe jobs %+v", v.ID, j)
		}
	}
	if _, ok, _ := e.runs.Get(ctx, c.ID); ok {
		t.Error("a trashed file must not be backfilled")
	}
	if again, err := e.runs.Backfill(ctx, e.q, 10); err != nil || again != 0 {
		t.Errorf("second Backfill = %d, %v; want 0", again, err)
	}
}
