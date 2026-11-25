// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/notes"
)

// Register registers extract_text, transcribe, describe, analyze, chunk and note_transcribe on q,
// each with its StageKindOptions. The worker calls it once, besides Hooks. Each kind also gets an
// OnFailed hook for the jobs whose handler never got to record their end (failedForGood).
func (in *Ingest) Register(q *jobs.Queue) {
	for _, k := range []struct {
		kind string
		h    jobs.Handler
	}{
		{StageExtractText, in.ExtractText}, {StageTranscribe, in.Transcribe}, {StageDescribe, in.Describe},
		{StageAnalyze, in.Analyze}, {StageChunk, in.Chunk}, {JobNoteTranscribe, in.TranscribeNote},
	} {
		q.Register(k.kind, k.h, StageKindOptions[k.kind])
		q.OnFailed(k.kind, in.failedForGood)
	}
}

// failedForGood runs when the queue gives up on a P05 job. A job whose handler ended its last
// attempt has its stage (or its note) recorded already. One whose every worker died while it ran
// is failed by the queue at its next claim, without running: its stage was left running, so it
// becomes failed ("error") here and a producer releases what waits for it; a voice note still
// waiting for its transcript becomes failed.
func (in *Ingest) failedForGood(ctx context.Context, job jobs.Job, cause error) {
	warn := func(msg string, err error) {
		in.d.Logger.Warn(msg, slog.String("kind", job.Kind), slog.String("job_id", job.ID.String()), slog.String("error", err.Error()))
	}
	if job.Kind == JobNoteTranscribe {
		var nj NoteJob
		if err := json.Unmarshal(job.Payload, &nj); err != nil {
			warn("a failed note job has an unreadable payload", err)
			return
		}
		n, found, err := in.d.Notes.Get(ctx, nj.NoteID)
		if err != nil {
			warn("reading the note of a failed job", err)
			return
		}
		if !found || n.Kind != notes.KindVoice || n.TranscriptStatus == notes.TranscriptDone || n.TranscriptStatus == notes.TranscriptFailed {
			return
		}
		if _, err := in.d.Notes.SetTranscriptStatus(ctx, n.ID, notes.TranscriptFailed); err != nil {
			warn("marking the note of a failed job", err)
		}
		return
	}
	var v VersionJob
	if err := json.Unmarshal(job.Payload, &v); err != nil {
		warn("a failed stage job has an unreadable payload", err)
		return
	}
	run, found, err := in.d.Runs.Get(ctx, v.VersionID)
	if err != nil {
		warn("reading the run of a failed job", err)
		return
	}
	if !found {
		return
	}
	if st := run.Stages[job.Kind].State; st != Pending && st != Running {
		return // recorded by the handler
	}
	in.d.Logger.Warn("a stage job failed for good", slog.String("kind", job.Kind),
		slog.String("version_id", v.VersionID.String()), slog.String("error", cause.Error()))
	if err := in.d.Runs.SetStage(ctx, v.VersionID, job.Kind, Failed, "error"); err != nil {
		warn("marking the stage of a failed job", err)
		return
	}
	if isProducer(job.Kind) {
		if err := in.StageLeft(ctx, v.NodeID, v.VersionID, job.Kind); err != nil {
			warn("releasing the stages after a failed job", err)
		}
	}
}
