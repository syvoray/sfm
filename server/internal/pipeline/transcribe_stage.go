// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/google/uuid"
	"golang.org/x/text/language"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/extract"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/notes"
)

// transcriptProgress is the artifact "progress.transcribe": the window plan of a transcription
// and how far it got.
type transcriptProgress struct {
	ClipMS   int64               `json:"clip_ms"`
	Windows  []extract.Interval  `json:"windows"`
	Done     int                 `json:"done"`
	Language string              `json:"language"`
	Segments []TranscriptSegment `json:"segments"`
}

// progressEvery is how many windows a transcription does between two saves of its progress.
const progressEvery = 10

// Transcribe is the handler of transcribe jobs. Without a bound asr role it parks before decoding
// anything. Otherwise it decodes at most MediaMaxAnalyzed of the version to mono 16 kHz, cuts it
// with PlanAudioWindows (ASRMaxClipSeconds, or DefaultClipMS when the profile says nothing), sends
// each window to AI.Transcribe (no language hint, background), keeps one segment per window with
// non-blank text, and stores the "transcript" artifact. Progress is kept in the artifact
// "progress.transcribe" every 10 windows and before returning an error, and a later run that finds
// the same window plan starts at the first window not yet done.
//
// A bound model that is down parks the job before decoding too: the decoding of hours of audio
// would be thrown away.
func (in *Ingest) Transcribe(ctx context.Context, job jobs.Job) error {
	var v VersionJob
	if err := json.Unmarshal(job.Payload, &v); err != nil {
		return fmt.Errorf("transcribe: payload: %w", err)
	}
	_, ver, ok, err := in.current(ctx, v)
	if err != nil || !ok {
		return err
	}
	if err := in.roleReady(ai.RoleASR); err != nil {
		return in.finish(ctx, job, v, StageTranscribe, ai.RoleASR, err)
	}
	if err := in.d.Runs.SetStage(ctx, v.VersionID, StageTranscribe, Running, ""); err != nil {
		return err
	}
	err = in.transcribeVersion(ctx, v, ver)
	if errors.Is(err, errSuperseded) {
		return in.superseded(ctx, v, StageTranscribe)
	}
	return in.finish(ctx, job, v, StageTranscribe, ai.RoleASR, err)
}

// roleReady is ai.ErrNoModel or ai.ErrUnavailable when role cannot take work now.
func (in *Ingest) roleReady(role ai.Role) error {
	switch st := in.d.AI.Status(role); {
	case !st.Bound:
		return ai.ErrNoModel
	case !st.Available:
		return ai.ErrUnavailable
	}
	return nil
}

func (in *Ingest) transcribeVersion(ctx context.Context, v VersionJob, ver files.Version) error {
	path, cleanup, err := in.d.Blobs.LocalPath(ctx, ver.BlobSHA256)
	if err != nil {
		return fmt.Errorf("transcribe: the content of version %s: %w", ver.ID, err)
	}
	defer cleanup()
	dir, err := os.MkdirTemp(in.d.Config.WorkDir, "sfm-transcribe-*")
	if err != nil {
		return fmt.Errorf("transcribe: work directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	audio, err := in.d.Tools.DecodeAudio(ctx, path, filepath.Join(dir, "audio.wav"), in.d.Config.MediaMaxAnalyzed)
	if err != nil {
		return err
	}
	clip := in.clipMS()
	plan := transcriptProgress{ClipMS: clip, Windows: extract.PlanAudioWindows(audio.DurationMS, audio.Silences, clip)}
	var prog transcriptProgress
	if _, err := in.d.Artifacts.Get(ctx, ver.ID, artifactProgressTranscribe, &prog); err != nil {
		return err
	}
	if prog.ClipMS != plan.ClipMS || !slices.Equal(prog.Windows, plan.Windows) || prog.Done > len(plan.Windows) {
		prog = plan // another plan, or none: start over
	}
	save := func(p transcriptProgress) error {
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), bookkeepingWait)
		defer cancel()
		return in.d.Artifacts.Put(sctx, ver.ID, artifactProgressTranscribe, p)
	}
	prog, err = in.transcribeWindows(ctx, dir, audio.WAVPath, prog, "", save, func(ctx context.Context) error { return in.stillCurrent(ctx, v) })
	switch {
	case errors.Is(err, errSuperseded):
		return err
	case err != nil:
		if len(prog.Segments) > 0 { // the windows done stay readable, whatever happens to the rest
			in.keepArtifact(ctx, ver.ID, ArtifactTranscript, Transcript{Language: prog.Language, Segments: prog.Segments})
		}
		return err
	}
	return in.d.Artifacts.Put(ctx, ver.ID, ArtifactTranscript, Transcript{Language: prog.Language, Segments: prog.Segments})
}

// clipMS is the longest clip the asr model takes.
func (in *Ingest) clipMS() int64 {
	if l, ok := in.d.AI.Limits(ai.RoleASR); ok && l.ASRMaxClipSeconds > 0 {
		return int64(l.ASRMaxClipSeconds) * 1000
	}
	return extract.DefaultClipMS
}

// transcribeWindows sends every window of prog not yet done to AI.Transcribe (background), in
// order, cutting it from wav into dir, and keeps one segment per window with non-blank text; the
// language is the first one the model names. save, when not nil, keeps the progress every
// progressEvery windows and before an error is returned; check, when not nil, runs before each
// window and stops the loop with its error (errSuperseded once the version was replaced).
func (in *Ingest) transcribeWindows(ctx context.Context, dir, wav string, prog transcriptProgress, hint string,
	save func(transcriptProgress) error, check func(context.Context) error) (transcriptProgress, error) {
	fail := func(err error) (transcriptProgress, error) {
		if save != nil {
			if serr := save(prog); serr != nil {
				in.d.Logger.Warn("transcribe: the progress was not saved", slog.String("error", serr.Error()))
			}
		}
		return prog, err
	}
	clip := filepath.Join(dir, "window.wav")
	for prog.Done < len(prog.Windows) {
		if check != nil {
			if err := check(ctx); errors.Is(err, errSuperseded) {
				return prog, err // nothing to keep for a version nobody looks at
			} else if err != nil {
				return fail(err)
			}
		}
		w := prog.Windows[prog.Done]
		if err := extract.CutWAV(wav, clip, w); err != nil {
			return fail(fmt.Errorf("transcribe: cut window %d: %w", prog.Done+1, err))
		}
		text, lang, err := in.d.AI.Transcribe(ctx, clip, hint, true)
		if err != nil {
			return fail(fmt.Errorf("transcribe: window %d: %w", prog.Done+1, err))
		}
		if text = strings.TrimSpace(extract.StripNUL(text)); text != "" {
			prog.Segments = append(prog.Segments, TranscriptSegment{StartMS: w.StartMS, EndMS: w.EndMS, Text: text})
		}
		if prog.Language == "" {
			prog.Language = strings.TrimSpace(lang)
		}
		prog.Done++
		if save != nil && prog.Done%progressEvery == 0 && prog.Done < len(prog.Windows) {
			if err := save(prog); err != nil {
				return prog, err
			}
		}
	}
	return prog, nil
}

// TranscribeNote is the handler of note_transcribe jobs: it transcribes the whole recording (at most
// NoteMaxDuration, same windows) with the ISO 639-1 code of the note's language hint, or of the
// space's metadata language when the note has none, and stores the text with notes.SetTranscript. A note that
// is gone, is not a voice note, or is already done (the user typed the transcript) needs nothing.
// Availability errors leave the note pending (no_model for ErrNoModel) and park the job;
// ErrUnparseable, ErrNoAudio and the last failed attempt mark it failed.
func (in *Ingest) TranscribeNote(ctx context.Context, job jobs.Job) error {
	var nj NoteJob
	if err := json.Unmarshal(job.Payload, &nj); err != nil {
		return fmt.Errorf("note_transcribe: payload: %w", err)
	}
	n, found, err := in.d.Notes.Get(ctx, nj.NoteID)
	if err != nil {
		return err
	}
	if !found || n.Kind != notes.KindVoice || n.TranscriptStatus == notes.TranscriptDone {
		return nil
	}
	err = in.roleReady(ai.RoleASR)
	if err == nil {
		err = in.transcribeNote(ctx, n)
	}
	return in.noteOutcome(ctx, job, n, err)
}

func (in *Ingest) transcribeNote(ctx context.Context, n notes.Note) error {
	path, hint, cleanup, err := in.d.Notes.Recording(ctx, n.ID)
	if err != nil {
		return err
	}
	defer cleanup()
	if hint = asrLanguage(hint); hint == "" {
		hint = in.spaceLanguage(ctx, n.NodeID)
	}
	dir, err := os.MkdirTemp(in.d.Config.WorkDir, "sfm-transcribe-*")
	if err != nil {
		return fmt.Errorf("note_transcribe: work directory: %w", err)
	}
	defer func() { _ = os.RemoveAll(dir) }()

	audio, err := in.d.Tools.DecodeAudio(ctx, path, filepath.Join(dir, "audio.wav"), in.d.Config.NoteMaxDuration)
	if err != nil {
		return err
	}
	clip := in.clipMS()
	prog, err := in.transcribeWindows(ctx, dir, audio.WAVPath,
		transcriptProgress{ClipMS: clip, Windows: extract.PlanAudioWindows(audio.DurationMS, audio.Silences, clip)}, hint, nil, nil)
	if err != nil {
		return err
	}
	texts := make([]string, len(prog.Segments))
	for i, s := range prog.Segments {
		texts[i] = s.Text
	}
	_, err = in.d.Notes.SetTranscript(ctx, n.ID, strings.Join(texts, " "), prog.Language)
	return err
}

// spaceLanguage is asrLanguage of the metadata language of the space of a file, or "" when it
// cannot be read.
func (in *Ingest) spaceLanguage(ctx context.Context, nodeID uuid.UUID) string {
	node, err := in.d.Files.Node(ctx, nodeID)
	if err != nil {
		return ""
	}
	tag, err := in.d.Files.MetadataLanguage(ctx, node.SpaceID)
	if err != nil {
		return ""
	}
	return asrLanguage(tag)
}

// asrLanguage is the ISO 639-1 code the asr role takes ("pt" for "pt-BR"), or "" when tag does not
// parse, names no language ("und") or one without a two-letter code: the model then detects it.
func asrLanguage(tag string) string {
	t, err := language.Parse(tag)
	if err != nil {
		return ""
	}
	base, conf := t.Base()
	if conf != language.Exact || len(base.String()) != 2 {
		return ""
	}
	return base.String()
}

// noteOutcome turns how a note's transcription ended into the note's transcript status and what the
// job returns. A transcript that was stored is done already.
func (in *Ingest) noteOutcome(ctx context.Context, job jobs.Job, n notes.Note, err error) error {
	if err == nil {
		return nil
	}
	state, _, jobErr := Classify(ai.RoleASR, err, job.Attempt >= StageKindOptions[job.Kind].MaxAttempts)
	status := notes.TranscriptPending
	switch state {
	case NoModel:
		status = notes.TranscriptNoModel
	case Failed, Skipped:
		status = notes.TranscriptFailed
	}
	if status != n.TranscriptStatus {
		bctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), bookkeepingWait)
		defer cancel()
		if _, serr := in.d.Notes.SetTranscriptStatus(bctx, n.ID, status); serr != nil {
			return serr
		}
	}
	return jobErr
}
