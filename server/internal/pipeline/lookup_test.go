// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/pipeline"
)

func TestLookupReturnsViewsOfVersionsWithRuns(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	_, a := e.w.PutFile(t, ctx, e.w.Root.ID, "a.txt", []byte("a"))
	_, b := e.w.PutFile(t, ctx, e.w.Root.ID, "b.txt", []byte("b"))
	if err := e.runs.SetStage(ctx, a.ID, pipeline.StageProbe, pipeline.Done, ""); err != nil {
		t.Fatal(err)
	}
	got, err := e.runs.Lookup(ctx, []uuid.UUID{a.ID, b.ID, uuid.Must(uuid.NewV7())})
	if err != nil || len(got) != 2 {
		t.Fatalf("Lookup = %v, %v", got, err)
	}
	if va := got[a.ID]; va.VersionID != a.ID || va.Status != "ready" || va.Stages["probe"].State != "done" || va.Stages["probe"].UpdatedAt.IsZero() {
		t.Errorf("a = %+v", va)
	}
	if vb := got[b.ID]; vb.Status != "processing" || vb.Stages["probe"].State != "pending" {
		t.Errorf("b = %+v", vb)
	}
}

func TestHydrateFillsThePipeline(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	e.w.Files.SetPipelineLookup(e.runs.Lookup)
	n, v := e.w.PutFile(t, ctx, e.w.Root.ID, "a.txt", []byte("a"))
	views, err := e.w.Files.Hydrate(ctx, auth.Principal{UserID: e.w.UserID, Role: auth.RoleUser}, []uuid.UUID{n.ID})
	if err != nil || len(views) != 1 {
		t.Fatalf("Hydrate = %v, %v", views, err)
	}
	if p := views[0].Pipeline; p == nil || p.VersionID != v.ID || p.Status != "processing" || p.Stages["probe"].State != "pending" {
		t.Errorf("pipeline = %+v", p)
	}
}
