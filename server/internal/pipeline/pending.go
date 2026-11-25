// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"context"
	"fmt"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/extract"
)

// PendingJob is one queued or parked job of a stage that calls a model, with what the estimate needs.
type PendingJob struct {
	Kind       string // StageAnalyze, StageDescribe, StageTranscribe or JobNoteTranscribe
	MediaKind  string // the version's probe; "" for a note
	DurationMS int64  // the probe's duration, or the voice note's
	Pages      int    // the probe's page count
}

const (
	// PendingAnalyzeTokens is the input estimate of one analysis: the default chat window less the reply.
	PendingAnalyzeTokens = DefaultContextTokens - AnalysisOutputTokens
	// PendingImageTokens is what one image weighs in a vision prompt (ai.EstimatePrompt counts 1600).
	PendingImageTokens = ImageTokens // Task 13
)

// EstimatePending is the work role still has in pending, in the role's unit (ai.UnitOf): input tokens
// for chat and vision, audio seconds for asr. embed (the index of P06) and rerank (interactive only)
// have no work here and get (0, 0).
//
// Per job, with ms the duration cut to cfg.MediaMaxAnalyzed: an analysis is one call of
// PendingAnalyzeTokens; the describe of a document is min(Pages, cfg.VisionMaxPDFPages) calls of one
// image, that of a video one call per PlanVideoWindows window with the images PickFrames gives it
// without scenes, and any other describe one image; a transcription is one call per PlanAudioWindows
// window (DefaultClipMS, no silences) and ms/1000 seconds, a voice note's with its whole length.
// Every job counts at least one call, and a describe at least one image.
func EstimatePending(role ai.Role, pending []PendingJob, cfg IngestConfig) (calls int64, units float64) {
	for _, j := range pending {
		ms := max(j.DurationMS, 0)
		if cfg.MediaMaxAnalyzed > 0 && j.Kind != JobNoteTranscribe {
			ms = min(ms, cfg.MediaMaxAnalyzed.Milliseconds())
		}
		switch {
		case role == ai.RoleChat && j.Kind == StageAnalyze:
			calls++
			units += PendingAnalyzeTokens
		case role == ai.RoleVision && j.Kind == StageDescribe:
			c, images := describeWork(j, ms, cfg)
			calls += c
			units += float64(images * PendingImageTokens)
		case role == ai.RoleASR && (j.Kind == StageTranscribe || j.Kind == JobNoteTranscribe):
			calls += max(1, int64(len(extract.PlanAudioWindows(ms, nil, extract.DefaultClipMS))))
			units += float64(ms) / 1000
		}
	}
	return calls, units
}

// describeWork is the calls and the images of one pending describe.
func describeWork(j PendingJob, ms int64, cfg IngestConfig) (calls, images int64) {
	switch j.MediaKind {
	case "document":
		calls = int64(min(j.Pages, cfg.VisionMaxPDFPages))
		images = calls
	case "video":
		for _, w := range extract.PlanVideoWindows(ms, extract.VideoWindowMS, extract.MaxVideoWindows) {
			calls++
			images += int64(len(extract.PickFrames(w, nil, extract.MaxWindowFrames)))
		}
	}
	return max(calls, 1), max(images, 1)
}

// PendingWork is the ai.PendingWork of the ingestion (contract §4.10): it reads the queued and parked
// jobs of analyze, describe, transcribe and note_transcribe and estimates them with EstimatePending.
// The composition root registers it with ai.Service.SetPendingWork (Task 20).
func (in *Ingest) PendingWork(ctx context.Context, role ai.Role) (calls int64, units float64, err error) {
	if role != ai.RoleChat && role != ai.RoleVision && role != ai.RoleASR {
		return 0, 0, nil
	}
	rows, err := in.d.Store.Queries().ListPendingAIJobs(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("pipeline: pending AI jobs: %w", err)
	}
	pending := make([]PendingJob, len(rows))
	for i, r := range rows {
		pending[i] = PendingJob{Kind: r.Kind, MediaKind: r.MediaKind, DurationMS: r.DurationMs, Pages: int(r.Pages)}
	}
	calls, units = EstimatePending(role, pending, in.d.Config)
	return calls, units, nil
}
