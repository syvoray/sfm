// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline_test

import (
	"bytes"
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/notes"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/testutil/exttool"
	"github.com/syvoray/sfm/server/internal/testutil/ingesttest"
)

func waitFlow(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func waitFlowRun(t *testing.T, h *ingesttest.Harness, v files.Version, what string, cond func(pipeline.Run) bool) pipeline.Run {
	t.Helper()
	var run pipeline.Run
	waitFlow(t, what, func() bool {
		r, found, err := h.Env.Runs.Get(context.Background(), v.ID)
		if err != nil {
			t.Fatal(err)
		}
		run = r
		return found && cond(r)
	})
	return run
}

func analyzeCalls(h *ingesttest.Harness) []string {
	var out []string
	for _, c := range h.AI.Chats() {
		if c.Req.Use == ai.UseAnalyze && len(c.Req.Schema) > 0 && c.Err == nil {
			text, _ := parts(c.Req)
			out = append(out, text)
		}
	}
	return out
}

func TestFlowTextFileReachesReady(t *testing.T) {
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	script(h, "analysis", analysisReply)
	h.RunQueue(t)
	node, v := h.Env.AddFile(t, "contrato.txt", []byte("Contrato de locação.\n\nO aluguel é de R$ 2.500,00 por mês."))
	run := waitFlowRun(t, h, v, "status ready", func(r pipeline.Run) bool { return r.Status == "ready" })
	for _, s := range []string{E, A, C} {
		if run.Stages[s].State != pipeline.Done {
			t.Errorf("%s = %+v", s, run.Stages[s])
		}
	}
	for _, s := range []string{T, D} {
		if run.Stages[s].State != pipeline.Skipped {
			t.Errorf("%s = %+v", s, run.Stages[s])
		}
	}
	chunks, _ := h.Chunks.ForNode(ctx, node.ID)
	if len(chunks) == 0 || !strings.Contains(chunks[0].Text, "R$ 2.500,00") {
		t.Errorf("chunks = %+v", chunks)
	}
	if d, found, _ := h.Analyses.Details(ctx, node.ID); !found || d.Category != "legal" {
		t.Errorf("analysis = %+v found=%v", d, found)
	}
}

func TestFlowAudioOutageParksAndResumes(t *testing.T) {
	exttool.Require(t, "ffmpeg", "ffprobe")
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t), func(d *pipeline.IngestDeps) { d.Config.AnalyzeDebounce = 200 * time.Millisecond })
	var down atomic.Bool
	down.Store(true)
	h.AI.FailTranscribe = func(int) error {
		if down.Load() {
			return ai.ErrUnavailable
		}
		return nil
	}
	h.RunQueue(t)
	_, v := h.Env.AddFile(t, "reuniao.m4a", speech(t))

	run := waitFlowRun(t, h, v, "transcribe parked while analyze and chunk go on", func(r pipeline.Run) bool {
		return r.Stages[T].State == pipeline.WaitingModel && r.Stages[A].State == pipeline.Done && r.Stages[C].State == pipeline.Done
	})
	if run.Status != "partial" || run.Stages[T].Reason != "model:asr" {
		t.Errorf("run = %+v", run)
	}
	if got := analyzeCalls(h); len(got) != 1 || strings.Contains(got[0], "<<<BEGIN transcript>>>") {
		t.Fatalf("the first analysis runs without the transcript: %d calls", len(got))
	}

	down.Store(false)
	if _, err := h.Env.Jobs.Release(ctx, "model:asr"); err != nil {
		t.Fatal(err)
	}
	waitFlowRun(t, h, v, "status ready", func(r pipeline.Run) bool { return r.Status == "ready" })
	if segs := transcript(t, h, v).Segments; len(segs) != 3 {
		t.Errorf("segments = %+v", segs)
	}
	waitFlow(t, "a second analysis with the transcript", func() bool {
		got := analyzeCalls(h)
		return len(got) == 2 && strings.Contains(got[1], "<<<BEGIN transcript>>>")
	})
}

func TestFlowVoiceNoteIsTranscribedAndChunked(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	h.RunQueue(t)
	node, _ := h.Env.AddFile(t, "ata.txt", []byte("Ata da reunião."))
	raw := recording(t, "memo.wav", 2)
	n, err := h.Notes.CreateVoice(ctx, h.Env.Principal, node.ID, bytes.NewReader(raw), "audio/wav", "pt")
	if err != nil {
		t.Fatal(err)
	}
	waitFlow(t, "the note transcript", func() bool {
		got, _, _ := h.Notes.Get(ctx, n.ID)
		return got.TranscriptStatus == notes.TranscriptDone
	})
	if got, _, _ := h.Notes.Get(ctx, n.ID); got.Text != "fake transcript" {
		t.Errorf("note = %+v", got)
	}
	if got := noteChunks(t, h, node.ID); len(got) != 1 || got[0].Text != "fake transcript" {
		t.Errorf("note chunks = %+v", got)
	}
}
