// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline_test

import (
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/testutil/ingesttest"
)

// setup adds a file, writes its probe and runs AfterProbe; the queue is reset first.
func setup(t *testing.T, h *ingesttest.Harness, name string, p pipeline.Probe) (files.Node, files.Version) {
	t.Helper()
	node, v := h.Env.AddFile(t, name, []byte("content of "+name))
	h.Env.Probed(t, v, p)
	h.Queue.Reset()
	if err := h.AfterProbe(context.Background(), node.ID, v.ID, p); err != nil {
		t.Fatal(err)
	}
	return node, v
}

func stages(t *testing.T, h *ingesttest.Harness, v files.Version) map[string]pipeline.StageState {
	t.Helper()
	run, found, err := h.Env.Runs.Get(context.Background(), v.ID)
	if err != nil || !found {
		t.Fatalf("run: found=%v err=%v", found, err)
	}
	out := map[string]pipeline.StageState{}
	for k, s := range run.Stages {
		out[k] = s.State
	}
	return out
}

func setStage(t *testing.T, h *ingesttest.Harness, v files.Version, stage string, s pipeline.StageState) {
	t.Helper()
	if err := h.Env.Runs.SetStage(context.Background(), v.ID, stage, s, ""); err != nil {
		t.Fatal(err)
	}
}

func TestAfterProbeEnqueuesWhatCanStartNow(t *testing.T) {
	env := ingesttest.New(t)
	h := ingesttest.NewHarness(t, env)
	cases := []struct {
		file  string
		p     pipeline.Probe
		roles map[ai.Role]ai.RoleStatus
		want  []string
	}{
		{"a.pdf", pipeline.Probe{MediaKind: "document", MIME: "application/pdf"}, nil, []string{E}},
		{"v.mp4", pipeline.Probe{MediaKind: "video", MIME: "video/mp4", HasAudio: true, HasVideo: true}, nil, []string{T}},
		{"silent.mp4", pipeline.Probe{MediaKind: "video", MIME: "video/mp4", HasVideo: true}, nil, []string{D}},
		{"noasr.mp4", pipeline.Probe{MediaKind: "video", MIME: "video/mp4", HasAudio: true, HasVideo: true}, map[ai.Role]ai.RoleStatus{ai.RoleASR: {Role: ai.RoleASR}}, []string{T, D}},
		{"i.jpg", pipeline.Probe{MediaKind: "image", MIME: "image/jpeg"}, nil, []string{D}},
		{"a.zip", pipeline.Probe{MediaKind: "archive", MIME: "application/zip"}, nil, []string{A, C}},
	}
	for _, tc := range cases {
		h.AI.State = tc.roles
		node, v := setup(t, h, tc.file, tc.p)
		if got := h.Queue.Kinds(); !slices.Equal(got, tc.want) {
			t.Errorf("%s: enqueued %v, want %v", tc.file, got, tc.want)
		}
		for _, c := range h.Queue.Calls() {
			var payload pipeline.VersionJob
			b, _ := json.Marshal(c.Payload)
			_ = json.Unmarshal(b, &payload)
			if c.UniqueKey != v.ID.String() || c.Priority != jobs.PriorityNormal || payload != (pipeline.VersionJob{NodeID: node.ID, VersionID: v.ID}) || !c.RunAt.Equal(h.Now) {
				t.Errorf("%s: %s params = %+v", tc.file, c.Kind, c)
			}
		}
		want := pipeline.Plan(tc.p, h.AI.Status)
		got := stages(t, h, v)
		delete(got, pipeline.StageProbe)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s: stages %v, want %v", tc.file, got, want)
		}
	}

	// An imported file is probed at backfill priority (P02 part B): its AI stages stay behind uploads.
	node, v := env.AddFile(t, "imported.pdf", []byte("imported"))
	p := pipeline.Probe{MediaKind: "document", MIME: "application/pdf"}
	env.Probed(t, v, p)
	h.Queue.Reset()
	if err := h.AfterProbe(jobs.WithPriority(context.Background(), jobs.PriorityBackfill), node.ID, v.ID, p); err != nil {
		t.Fatal(err)
	}
	if c, ok := h.Queue.Last(E); !ok || c.Priority != jobs.PriorityBackfill {
		t.Errorf("imported file: extract_text = %+v, %v; want backfill priority", c, ok)
	}
}

func TestAfterProbeEnrichesTheProbeWithTika(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	h := ingesttest.NewHarness(t, env)
	h.Tika.Meta = map[string]any{"dc:title": "Rental contract", "dc:creator": "Ana Souza", "xmpTPg:NPages": "3",
		"dcterms:created": "2024-03-15T12:00:00Z", "exif:DateTimeOriginal": "2023-07-01T10:20:30",
		"geo:lat": "-23.55", "geo:long": "-46.63", "tiff:Make": "Canon", "tiff:Model": "EOS R6"}

	_, v := setup(t, h, "contrato.pdf", pipeline.Probe{MediaKind: "document", MIME: "application/pdf", Extension: "pdf"})
	var p pipeline.Probe
	if _, err := env.Artifacts.Get(ctx, v.ID, "probe", &p); err != nil {
		t.Fatal(err)
	}
	if p.Pages == nil || *p.Pages != 3 || p.Extra["title"] != "Rental contract" || p.Extra["author"] != "Ana Souza" ||
		p.Extra["created"] != "2024-03-15T12:00:00Z" || p.Extra["camera"] != "Canon EOS R6" {
		t.Errorf("enriched probe = %+v", p)
	}
	if p.CapturedAt == nil || !p.CapturedAt.Equal(time.Date(2023, 7, 1, 10, 20, 30, 0, time.UTC)) || p.Latitude == nil || *p.Latitude != -23.55 {
		t.Errorf("captured %v lat %v", p.CapturedAt, p.Latitude)
	}

	five := 5
	_, v2 := setup(t, h, "keep.pdf", pipeline.Probe{MediaKind: "document", MIME: "application/pdf", Pages: &five})
	var p2 pipeline.Probe
	_, _ = env.Artifacts.Get(ctx, v2.ID, "probe", &p2)
	if p2.Pages == nil || *p2.Pages != 5 {
		t.Errorf("a value the probe already had must win: %v", p2.Pages)
	}

	before := len(h.Tika.Paths())
	setup(t, h, "notes.txt", pipeline.Probe{MediaKind: "document", MIME: "text/plain"})
	if len(h.Tika.Paths()) != before {
		t.Error("plain text must not be sent to Tika")
	}
}

func TestAfterProbeSurvivesTikaFailure(t *testing.T) {
	env := ingesttest.New(t)
	h := ingesttest.NewHarness(t, env)
	h.Tika.Status = http.StatusServiceUnavailable
	_, v := setup(t, h, "a.pdf", pipeline.Probe{MediaKind: "document", MIME: "application/pdf"})
	if got := stages(t, h, v)[E]; got != pipeline.Pending {
		t.Errorf("extract_text = %s, want pending despite Tika being down", got)
	}
	if got := h.Queue.Kinds(); !slices.Equal(got, []string{E}) {
		t.Errorf("enqueued %v", got)
	}
}

func TestStageLeftReleasesVideoDescribeOnlyOnce(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	h := ingesttest.NewHarness(t, env)
	node, v := setup(t, h, "v.mp4", pipeline.Probe{MediaKind: "video", MIME: "video/mp4", HasAudio: true, HasVideo: true})

	h.Queue.Reset()
	setStage(t, h, v, T, pipeline.WaitingModel) // leaving pending/running by parking also releases describe
	if err := h.StageLeft(ctx, node.ID, v.ID, T); err != nil {
		t.Fatal(err)
	}
	if got := h.Queue.Kinds(); !slices.Equal(got, []string{C, D}) {
		t.Fatalf("after transcribe left: %v, want chunk and describe (analyze waits for describe)", got)
	}

	h.Queue.Reset()
	setStage(t, h, v, D, pipeline.Done)
	if err := h.StageLeft(ctx, node.ID, v.ID, D); err != nil {
		t.Fatal(err)
	}
	a, _ := h.Queue.Last(A)
	if got := h.Queue.Kinds(); !slices.Equal(got, []string{C, A}) || !a.RunAt.Equal(h.Now) {
		t.Fatalf("after describe: %v, analyze at %v (want now)", got, a.RunAt)
	}

	setStage(t, h, v, A, pipeline.Done)
	h.Queue.Reset()
	setStage(t, h, v, T, pipeline.Done) // the late transcript
	if err := h.StageLeft(ctx, node.ID, v.ID, T); err != nil {
		t.Fatal(err)
	}
	a, _ = h.Queue.Last(A)
	if got := h.Queue.Kinds(); !slices.Equal(got, []string{C, A}) || !a.RunAt.Equal(h.Now.Add(60*time.Second)) {
		t.Errorf("late transcript: %v, analyze at %v; want chunk and analyze in 60 s, never describe again", got, a.RunAt)
	}
}

func TestStageLeftDecidesTheDescribeOfAPDF(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	h := ingesttest.NewHarness(t, env)
	pdf := pipeline.Probe{MediaKind: "document", MIME: "application/pdf"}

	scanned, vs := setup(t, h, "scanned.pdf", pdf)
	if err := env.Artifacts.Put(ctx, vs.ID, pipeline.ArtifactText, pipeline.TextDoc{Pages: []pipeline.TextPage{{Page: 1, Text: "cover page text"}, {Page: 2, NeedsVision: true}}}); err != nil {
		t.Fatal(err)
	}
	setStage(t, h, vs, E, pipeline.Done)
	h.Queue.Reset()
	if err := h.StageLeft(ctx, scanned.ID, vs.ID, E); err != nil {
		t.Fatal(err)
	}
	if got := h.Queue.Kinds(); !slices.Equal(got, []string{C, D}) {
		t.Errorf("scanned pages: %v, want chunk and describe", got)
	}

	plain, vp := setup(t, h, "plain.pdf", pdf)
	_ = env.Artifacts.Put(ctx, vp.ID, pipeline.ArtifactText, pipeline.TextDoc{Pages: []pipeline.TextPage{{Page: 1, Text: "all text here"}}})
	setStage(t, h, vp, E, pipeline.Done)
	h.Queue.Reset()
	if err := h.StageLeft(ctx, plain.ID, vp.ID, E); err != nil {
		t.Fatal(err)
	}
	run, _, _ := env.Runs.Get(ctx, vp.ID)
	if got := h.Queue.Kinds(); !slices.Equal(got, []string{C, A}) || run.Stages[D].State != pipeline.Skipped || run.Stages[D].Reason != "no_scanned_pages" {
		t.Errorf("no scanned pages: %v, describe %+v", got, run.Stages[D])
	}
}

func TestVisionPageLimitZeroSkipsScannedPages(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	h := ingesttest.NewHarness(t, env, func(d *pipeline.IngestDeps) { d.Config.VisionMaxPDFPages = 0 })
	node, v := setup(t, h, "scanned.pdf", pipeline.Probe{MediaKind: "document", MIME: "application/pdf"})
	_ = env.Artifacts.Put(ctx, v.ID, pipeline.ArtifactText, pipeline.TextDoc{Pages: []pipeline.TextPage{{Page: 1, NeedsVision: true}}})
	setStage(t, h, v, E, pipeline.Done)
	if err := h.StageLeft(ctx, node.ID, v.ID, E); err != nil {
		t.Fatal(err)
	}
	if got := stages(t, h, v)[D]; got != pipeline.Skipped {
		t.Errorf("describe = %s, want skipped when SFM_VISION_MAX_PDF_PAGES=0", got)
	}
}

func TestScheduleAnalyzeNowThenDebounced(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	h := ingesttest.NewHarness(t, env)
	node, v := setup(t, h, "a.zip", pipeline.Probe{MediaKind: "archive", MIME: "application/zip"})
	h.Queue.Reset()
	if err := h.ScheduleAnalyze(ctx, nil, node.ID, v.ID, jobs.PriorityInteractive); err != nil {
		t.Fatal(err)
	}
	first, _ := h.Queue.Last(A)
	setStage(t, h, v, A, pipeline.Done)
	if err := h.ScheduleAnalyze(ctx, nil, node.ID, v.ID, jobs.PriorityInteractive); err != nil {
		t.Fatal(err)
	}
	second, _ := h.Queue.Last(A)
	if !first.RunAt.Equal(h.Now) || !second.RunAt.Equal(h.Now.Add(60*time.Second)) ||
		first.UniqueKey != v.ID.String() || second.UniqueKey != v.ID.String() || second.Priority != jobs.PriorityInteractive {
		t.Errorf("first %+v\nsecond %+v", first, second)
	}
}

func TestReanalyze(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	h := ingesttest.NewHarness(t, env)
	node, v := setup(t, h, "a.pdf", pipeline.Probe{MediaKind: "document", MIME: "application/pdf"})
	for _, s := range []string{E, D, A, C} {
		setStage(t, h, v, s, pipeline.Done)
	}

	h.Queue.Reset()
	if err := h.Reanalyze(ctx, node.ID, false); err != nil {
		t.Fatal(err)
	}
	a, _ := h.Queue.Last(A)
	if got := h.Queue.Kinds(); !slices.Equal(got, []string{A}) || !a.RunAt.Equal(h.Now) || a.Priority != jobs.PriorityInteractive || stages(t, h, v)[A] != pipeline.Pending {
		t.Errorf("analysis only: %v %+v", got, a)
	}

	h.Queue.Reset()
	if err := h.Reanalyze(ctx, node.ID, true); err != nil {
		t.Fatal(err)
	}
	e, _ := h.Queue.Last(E)
	if got := h.Queue.Kinds(); !slices.Equal(got, []string{E}) || e.Priority != jobs.PriorityInteractive {
		t.Errorf("all: %v %+v", got, e)
	}
	if got := stages(t, h, v); got[E] != pipeline.Pending || got[D] != pipeline.Pending || got[A] != pipeline.Pending || got[C] != pipeline.Pending {
		t.Errorf("all must reset the plan: %v", got)
	}
}
