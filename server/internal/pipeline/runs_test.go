// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/metrics"
	"github.com/syvoray/sfm/server/internal/pipeline"
)

func TestSetStagePublishesProgress(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	n, v := e.w.PutFile(t, ctx, e.w.Root.ID, "a.txt", []byte("hello"))
	if got := e.pub.all(); len(got) != 0 {
		t.Fatalf("Start must not publish: %+v", got)
	}
	if err := e.runs.SetStage(ctx, v.ID, pipeline.StageProbe, pipeline.Running, ""); err != nil {
		t.Fatal(err)
	}
	got := e.pub.all()
	if len(got) != 1 || got[0].Type != "pipeline.progress" || got[0].UserID != nil ||
		got[0].SpaceID == nil || *got[0].SpaceID != e.w.SpaceID {
		t.Fatalf("events = %+v", got)
	}
	raw, _ := json.Marshal(got[0].Data)
	var data struct {
		NodeID    uuid.UUID `json:"node_id"`
		VersionID uuid.UUID `json:"version_id"`
		Status    string    `json:"status"`
		Stages    map[string]map[string]any
	}
	if err := json.Unmarshal(raw, &data); err != nil {
		t.Fatal(err)
	}
	probe := data.Stages["probe"]
	if data.NodeID != n.ID || data.VersionID != v.ID || data.Status != "processing" || probe["state"] != "running" || probe["updated_at"] == nil {
		t.Errorf("data = %s", raw)
	}
	if _, ok := probe["reason"]; ok {
		t.Errorf("empty reason must be omitted: %s", raw)
	}
}

func TestPartialCarriesTheReason(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	_, v := e.w.PutFile(t, ctx, e.w.Root.ID, "photo.jpg", []byte("not really"))
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(e.runs.AddStages(ctx, v.ID, map[string]pipeline.StageState{pipeline.StageDescribe: pipeline.Pending}))
	must(e.runs.SetStage(ctx, v.ID, pipeline.StageProbe, pipeline.Done, ""))
	must(e.runs.SetStage(ctx, v.ID, pipeline.StageDescribe, pipeline.WaitingModel, "model:vision"))
	run, _, _ := e.runs.Get(ctx, v.ID)
	if run.Status != "partial" || run.Stages["describe"].Reason != "model:vision" {
		t.Errorf("run = %+v", run)
	}
}

func TestConcurrentSetStageLosesNothing(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	_, v := e.w.PutFile(t, ctx, e.w.Root.ID, "clip.mp4", []byte("video"))
	err := e.runs.AddStages(ctx, v.ID, map[string]pipeline.StageState{
		pipeline.StageExtractText: pipeline.Pending, pipeline.StageTranscribe: pipeline.Pending, pipeline.StageDescribe: pipeline.Skipped,
	})
	if err != nil {
		t.Fatal(err)
	}
	if run, _, _ := e.runs.Get(ctx, v.ID); run.Status != "processing" || len(run.Stages) != 4 {
		t.Fatalf("after AddStages: %+v", run)
	}
	var wg sync.WaitGroup
	gate := make(chan struct{})
	for _, stage := range []string{pipeline.StageProbe, pipeline.StageExtractText, pipeline.StageTranscribe} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-gate
			if err := e.runs.SetStage(ctx, v.ID, stage, pipeline.Done, ""); err != nil {
				t.Error(err)
			}
		}()
	}
	close(gate)
	wg.Wait()
	run, _, _ := e.runs.Get(ctx, v.ID)
	for _, stage := range []string{"probe", "extract_text", "transcribe"} {
		if run.Stages[stage].State != pipeline.Done {
			t.Errorf("%s = %s: an update was lost", stage, run.Stages[stage].State)
		}
	}
	if run.Status != "ready" {
		t.Errorf("status = %s, want ready (describe is skipped)", run.Status)
	}
}

func TestSetStageWithoutRun(t *testing.T) {
	e := newEnv(t, true)
	err := e.runs.SetStage(context.Background(), uuid.Must(uuid.NewV7()), pipeline.StageProbe, pipeline.Done, "")
	if !errors.Is(err, pipeline.ErrNoRun) {
		t.Errorf("err = %v, want ErrNoRun", err)
	}
}

func TestRunsAndArtifactsGoAwayWithTheVersion(t *testing.T) {
	e := newEnv(t, true)
	ctx := context.Background()
	_, v1 := e.w.PutFile(t, ctx, e.w.Root.ID, "a.txt", []byte("1"))
	e.w.PutFile(t, ctx, e.w.Root.ID, "a.txt", []byte("2"))
	_, v3 := e.w.PutFile(t, ctx, e.w.Root.ID, "a.txt", []byte("3"))
	if err := e.arts.Put(ctx, v1.ID, pipeline.ArtifactProbe, pipeline.Probe{MediaKind: "document"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.w.Files.PruneVersions(ctx, 1, 100); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := e.runs.Get(ctx, v1.ID); ok {
		t.Error("the run of a pruned version survived")
	}
	var p pipeline.Probe
	if found, _ := e.arts.Get(ctx, v1.ID, pipeline.ArtifactProbe, &p); found {
		t.Error("the artifact of a pruned version survived")
	}
	if _, ok, _ := e.runs.Get(ctx, v3.ID); !ok {
		t.Error("the run of the current version is gone")
	}
}

func TestCollectorCountsRunsByStatus(t *testing.T) {
	e := newEnv(t, true)
	e.w.PutFile(t, context.Background(), e.w.Root.ID, "a.txt", []byte("1"))
	reg := metrics.New()
	reg.Registerer().MustRegister(e.runs.Collector())
	rec := httptest.NewRecorder()
	reg.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	if !strings.Contains(rec.Body.String(), `sfm_pipeline_runs{status="processing"} 1`) {
		t.Errorf("metrics:\n%s", rec.Body.String())
	}
}
