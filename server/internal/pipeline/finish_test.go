// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/notes"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/testutil/exttool"
	"github.com/syvoray/sfm/server/internal/testutil/ingesttest"
	"github.com/syvoray/sfm/server/internal/testutil/samples"
)

func TestFinishRecordsTheStateAndReleasesOnlyAfterProducers(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	h := ingesttest.NewHarness(t, env)
	node, v := setup(t, h, "a.zip", pipeline.Probe{MediaKind: "archive", MIME: "application/zip"})
	job := pipeline.VersionJob{NodeID: node.ID, VersionID: v.ID}

	h.Queue.Reset()
	if err := pipeline.Finish(h.Ingest, ctx, ingesttest.Job(C, v), job, C, "", nil); err != nil {
		t.Fatal(err)
	}
	if got := stages(t, h, v)[C]; got != pipeline.Done || len(h.Queue.Calls()) != 0 {
		t.Errorf("chunk: %s, enqueued %v; want done and nothing enqueued (chunk never calls StageLeft)", got, h.Queue.Kinds())
	}

	// A retry leaves the stage pending: no flow rule runs yet.
	setStage(t, h, v, E, pipeline.Running)
	boom := errors.New("tika: 503 TIMEOUT")
	if err := pipeline.Finish(h.Ingest, ctx, ingesttest.Job(E, v), job, E, "", boom); !errors.Is(err, boom) {
		t.Errorf("retry: job error %v, want the cause", err)
	}
	if got := stages(t, h, v)[E]; got != pipeline.Pending || len(h.Queue.Calls()) != 0 {
		t.Errorf("retry: %s, enqueued %v", got, h.Queue.Kinds())
	}

	// The last attempt fails the stage, and a producer that failed releases chunk and analyze.
	last := ingesttest.Job(E, v)
	last.Attempt = pipeline.StageKindOptions[E].MaxAttempts
	if err := pipeline.Finish(h.Ingest, ctx, last, job, E, "", boom); !errors.Is(err, boom) {
		t.Errorf("last attempt: job error %v", err)
	}
	run, _, _ := env.Runs.Get(ctx, v.ID)
	if run.Stages[E].State != pipeline.Failed || run.Stages[E].Reason != "error" || !slices.Equal(h.Queue.Kinds(), []string{C, A}) {
		t.Errorf("last attempt: %+v, enqueued %v", run.Stages[E], h.Queue.Kinds())
	}

	// A job whose own context ran out still gets its stage recorded.
	setStage(t, h, v, E, pipeline.Running)
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	if err := pipeline.Finish(h.Ingest, cctx, ingesttest.Job(E, v), job, E, "", context.Canceled); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled job: %v", err)
	}
	if got := stages(t, h, v)[E]; got != pipeline.Pending {
		t.Errorf("cancelled job: stage %s, want pending (retry)", got)
	}
}

func TestCurrentRefusesSupersededVersions(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	h := ingesttest.NewHarness(t, env)
	n1, v1 := env.AddFile(t, "a.txt", []byte("one"))
	if _, got, ok, err := pipeline.Current(h.Ingest, ctx, pipeline.VersionJob{NodeID: n1.ID, VersionID: v1.ID}); err != nil || !ok || got.ID != v1.ID {
		t.Fatalf("current version: ok=%v err=%v", ok, err)
	}
	_, v2 := env.AddFile(t, "a.txt", []byte("two")) // a new version of the same file
	if _, _, ok, err := pipeline.Current(h.Ingest, ctx, pipeline.VersionJob{NodeID: n1.ID, VersionID: v1.ID}); err != nil || ok {
		t.Errorf("superseded version: ok=%v err=%v, want false", ok, err)
	}
	if _, _, ok, err := pipeline.Current(h.Ingest, ctx, pipeline.VersionJob{NodeID: v2.ID, VersionID: v2.ID}); err != nil || ok {
		t.Errorf("unknown node: ok=%v err=%v, want false", ok, err)
	}
}

func TestScheduleAnalyzeAddsTheStageToOlderRuns(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	h := ingesttest.NewHarness(t, env)
	node, v := env.AddFile(t, "old.txt", []byte("probed before P05")) // a run with the probe stage only
	if err := h.ScheduleAnalyze(ctx, nil, node.ID, v.ID, jobs.PriorityNormal); err != nil {
		t.Fatal(err)
	}
	a, ok := h.Queue.Last(A)
	if got := stages(t, h, v)[A]; got != pipeline.Pending || !ok || !a.RunAt.Equal(h.Now) {
		t.Errorf("analyze stage %q, job %+v", got, a)
	}
}

func TestAfterProbeKeepsTheProbesOwnExtra(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	h := ingesttest.NewHarness(t, env)
	h.Tika.Meta = map[string]any{"dc:creator": "Tika's author", "dc:title": "Tika's title"}
	_, v := setup(t, h, "a.pdf", pipeline.Probe{MediaKind: "document", MIME: "application/pdf", Extra: map[string]any{"author": "Probe's author"}})
	var p pipeline.Probe
	if _, err := env.Artifacts.Get(ctx, v.ID, pipeline.ArtifactProbe, &p); err != nil {
		t.Fatal(err)
	}
	if p.Extra["author"] != "Probe's author" || p.Extra["title"] != "Tika's title" {
		t.Errorf("extra = %v", p.Extra)
	}
}

func TestNoteHookEnqueuesTranscriptionAndAnalysis(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	h := ingesttest.NewHarness(t, env)
	node, v := setup(t, h, "a.zip", pipeline.Probe{MediaKind: "archive", MIME: "application/zip"})

	h.Queue.Reset()
	if _, err := h.Notes.CreateText(ctx, env.Principal, node.ID, "a typed note"); err != nil {
		t.Fatal(err)
	}
	a, ok := h.Queue.Last(A)
	if !slices.Equal(h.Queue.Kinds(), []string{A}) || !ok || a.Priority != jobs.PriorityInteractive || a.UniqueKey != v.ID.String() {
		t.Errorf("text note: %v %+v", h.Queue.Kinds(), a)
	}

	exttool.Require(t, "ffmpeg", "ffprobe")
	raw, err := os.ReadFile(samples.Audio(t, t.TempDir(), "memo.wav", 2))
	if err != nil {
		t.Fatal(err)
	}
	h.Queue.Reset()
	n, err := h.Notes.CreateVoice(ctx, env.Principal, node.ID, bytes.NewReader(raw), "audio/wav", "")
	if err != nil {
		t.Fatal(err)
	}
	tr, ok := h.Queue.Last(pipeline.JobNoteTranscribe)
	if !slices.Equal(h.Queue.Kinds(), []string{pipeline.JobNoteTranscribe}) || !ok || tr.UniqueKey != n.ID.String() ||
		tr.Priority != jobs.PriorityInteractive || tr.Payload != (pipeline.NoteJob{NoteID: n.ID}) {
		t.Errorf("voice note: %v %+v", h.Queue.Kinds(), tr)
	}
}

func TestFailedForGoodRecordsAbandonedJobs(t *testing.T) {
	exttool.Require(t, "ffmpeg", "ffprobe")
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	_, v := setup(t, h, "a.pdf", pipeline.Probe{MediaKind: "document", MIME: "application/pdf"})
	abandoned := errors.New("abandoned after 3 attempts: the worker running it was lost")

	setStage(t, h, v, E, pipeline.Running) // every worker that ran it died
	h.Queue.Reset()
	pipeline.FailedForGood(h.Ingest, ctx, ingesttest.Job(E, v), abandoned)
	run, _, _ := h.Env.Runs.Get(ctx, v.ID)
	if run.Stages[E].State != pipeline.Failed || run.Stages[E].Reason != "error" || !slices.Equal(h.Queue.Kinds(), []string{C, A}) {
		t.Errorf("abandoned stage: %+v, enqueued %v; want failed and the flow released", run.Stages[E], h.Queue.Kinds())
	}

	// A stage its handler recorded stays as it is.
	if err := h.Env.Runs.SetStage(ctx, v.ID, E, pipeline.Failed, "unparseable"); err != nil {
		t.Fatal(err)
	}
	h.Queue.Reset()
	pipeline.FailedForGood(h.Ingest, ctx, ingesttest.Job(E, v), errors.New("last attempt"))
	if run, _, _ := h.Env.Runs.Get(ctx, v.ID); run.Stages[E].Reason != "unparseable" || len(h.Queue.Calls()) != 0 {
		t.Errorf("recorded stage: %+v, enqueued %v", run.Stages[E], h.Queue.Kinds())
	}

	node, _ := h.Env.AddFile(t, "b.pdf", []byte("%PDF"))
	n, err := h.Notes.CreateVoice(ctx, h.Env.Principal, node.ID, bytes.NewReader(recording(t, "memo.wav", 2)), "audio/wav", "")
	if err != nil {
		t.Fatal(err)
	}
	pipeline.FailedForGood(h.Ingest, ctx, ingesttest.NoteJob(n.ID), abandoned)
	if got, _, _ := h.Notes.Get(ctx, n.ID); got.TranscriptStatus != notes.TranscriptFailed {
		t.Errorf("abandoned note job: %s, want failed", got.TranscriptStatus)
	}
}

// A video's describe waits for its transcript; when vision has no model (or is down) it must still
// get its job once the transcript is done, or binding vision later would wake nothing.
func TestVideoDescribeGetsItsJobWhenVisionWaits(t *testing.T) {
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	for _, tc := range []struct {
		name   string
		vision ai.RoleStatus
	}{{"no_model", ai.RoleStatus{Role: ai.RoleVision}}, {"waiting_model", ai.RoleStatus{Role: ai.RoleVision, Bound: true}}} {
		h.AI.State = map[ai.Role]ai.RoleStatus{ai.RoleVision: tc.vision}
		node, v := setup(t, h, tc.name+".mp4", pipeline.Probe{MediaKind: "video", MIME: "video/mp4", HasAudio: true, HasVideo: true})
		setStage(t, h, v, T, pipeline.Done)
		if err := h.StageLeft(ctx, node.ID, v.ID, T); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(h.Queue.Kinds(), D) {
			t.Errorf("%s: no describe job after the transcript: %v", tc.name, h.Queue.Kinds())
		}
	}
}

func TestReanalyzeSaysWhenTheChatRoleCannotWork(t *testing.T) {
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	h.AI.State = map[ai.Role]ai.RoleStatus{ai.RoleChat: {Role: ai.RoleChat}}
	node, v := setup(t, h, "lista.txt", pipeline.Probe{MediaKind: "document", MIME: "text/plain"})
	setStage(t, h, v, E, pipeline.Done)
	setStage(t, h, v, C, pipeline.Done)
	if err := h.Reanalyze(ctx, node.ID, false); err != nil {
		t.Fatal(err)
	}
	if s := runState(t, h, v, A); s.State != pipeline.NoModel || s.Reason != "nomodel:chat" {
		t.Errorf("analyze = %+v; pending would read as processing while its job stays parked", s)
	}
	if run, _, _ := h.Env.Runs.Get(ctx, v.ID); run.Status == pipeline.StatusProcessing {
		t.Errorf("run status %s", run.Status)
	}
}

func TestReanalyzeAllBeforeTheProbeIsAConflict(t *testing.T) {
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	node, _ := h.Env.AddFile(t, "novo.pdf", []byte("%PDF")) // not probed yet
	var ae *apperr.Error
	if err := h.Reanalyze(context.Background(), node.ID, true); !errors.As(err, &ae) || ae.Kind != apperr.Conflict || ae.Code != "not_probed" {
		t.Errorf("err = %v, want conflict not_probed", err)
	}
}

func TestNoteWhileProducersRunSchedulesNothing(t *testing.T) {
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	node, v := setup(t, h, "a.pdf", pipeline.Probe{MediaKind: "document", MIME: "application/pdf"}) // extract_text pending
	h.Queue.Reset()
	if _, err := h.Notes.CreateText(ctx, h.Env.Principal, node.ID, "nota"); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(h.Queue.Kinds(), A) {
		t.Errorf("analyze enqueued while extract_text is expected: %v (StageLeft schedules it, with the note)", h.Queue.Kinds())
	}
	_ = h.Env.Artifacts.Put(ctx, v.ID, pipeline.ArtifactText, pipeline.TextDoc{Pages: []pipeline.TextPage{{Page: 1, Text: "texto suficiente"}}})
	setStage(t, h, v, E, pipeline.Done)
	if err := h.StageLeft(ctx, node.ID, v.ID, E); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(h.Queue.Kinds(), A) {
		t.Errorf("after extract_text: %v", h.Queue.Kinds())
	}
}

func TestScheduleAnalyzeWhileItRunsIsDebounced(t *testing.T) {
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	node, v := setup(t, h, "a.zip", pipeline.Probe{MediaKind: "archive", MIME: "application/zip"})
	setStage(t, h, v, A, pipeline.Running)
	h.Queue.Reset()
	if err := h.ScheduleAnalyze(ctx, nil, node.ID, v.ID, jobs.PriorityInteractive); err != nil {
		t.Fatal(err)
	}
	if a, _ := h.Queue.Last(A); !a.RunAt.Equal(h.Now.Add(60 * time.Second)) {
		t.Errorf("analyze at %v, want after the debounce, so that it starts after the running one", a.RunAt)
	}
}

// The note hook runs inside the note's transaction; a second pool connection for its reads would
// deadlock the pool under as many concurrent note writes as it has connections.
func TestNoteMutationsNeedOneConnection(t *testing.T) {
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	node, _ := setup(t, h, "a.txt", pipeline.Probe{MediaKind: "document", MIME: "text/plain"})
	pool := h.Env.Store.Pool()
	var held []*pgxpool.Conn
	defer func() {
		for _, c := range held {
			c.Release()
		}
	}()
	for pool.Stat().AcquiredConns() < pool.Stat().MaxConns()-1 {
		c, err := pool.Acquire(ctx)
		if err != nil {
			t.Fatal(err)
		}
		held = append(held, c)
	}
	nctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if _, err := h.Notes.CreateText(nctx, h.Env.Principal, node.ID, "uma nota"); err != nil {
		t.Errorf("a note write with one free connection: %v", err)
	}
}
