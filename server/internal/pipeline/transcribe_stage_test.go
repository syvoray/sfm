// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/extract"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/notes"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/testutil/exttool"
	"github.com/syvoray/sfm/server/internal/testutil/ingesttest"
	"github.com/syvoray/sfm/server/internal/testutil/samples"
)

func transcript(t *testing.T, h *ingesttest.Harness, v files.Version) pipeline.Transcript {
	t.Helper()
	var tr pipeline.Transcript
	if found, err := h.Env.Artifacts.Get(context.Background(), v.ID, pipeline.ArtifactTranscript, &tr); err != nil || !found {
		t.Fatalf("transcript: found=%v err=%v", found, err)
	}
	return tr
}

func speech(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile(samples.SpeechLike(t, t.TempDir()))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// recording is a voice note's audio: a 440 Hz tone in the format of name (P02 part B's samples.Audio).
func recording(t *testing.T, name string, seconds int) []byte {
	t.Helper()
	exttool.Require(t, "ffmpeg", "ffprobe")
	raw, err := os.ReadFile(samples.Audio(t, t.TempDir(), name, seconds))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

var audioProbe = pipeline.Probe{MediaKind: "audio", MIME: "audio/mp4", HasAudio: true}

func TestTranscribeCutsAtSilencesOneCallPerWindow(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	h.AI.Limit = map[ai.Role]ai.Limits{ai.RoleASR: {ASRMaxClipSeconds: 30}}
	_, v := addProbed(t, h, "fala.m4a", speech(t), audioProbe)
	if err := h.Transcribe(context.Background(), ingesttest.Job(T, v)); err != nil {
		t.Fatal(err)
	}
	if n := len(h.AI.Transcribed()); n != 3 {
		t.Errorf("%d transcription calls, want one per window (3)", n)
	}
	segs := transcript(t, h, v).Segments
	if len(segs) != 3 {
		t.Fatalf("segments = %+v", segs)
	}
	near := func(got, want int64) bool { return got >= want-150 && got <= want+150 }
	if segs[0].StartMS != 0 || !near(segs[0].EndMS, 12306) || !near(segs[1].EndMS, 41006) || !near(segs[2].EndMS, 50000) {
		t.Errorf("segments = %+v, want windows cut in the silences", segs)
	}
	for _, s := range segs {
		if s.EndMS-s.StartMS > 30000 || s.Text != "fake transcript" {
			t.Errorf("segment %+v", s)
		}
	}
	if s := runState(t, h, v, T); s.State != pipeline.Done {
		t.Errorf("transcribe = %+v", s)
	}
	if got := h.Queue.Kinds(); !slices.Equal(got, []string{C, A}) {
		t.Errorf("enqueued %v", got)
	}
}

func TestTranscribeRespectsTheModelClipLimit(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	h.AI.Limit = map[ai.Role]ai.Limits{ai.RoleASR: {ASRMaxClipSeconds: 10}}
	_, v := addProbed(t, h, "fala.m4a", speech(t), audioProbe)
	if err := h.Transcribe(context.Background(), ingesttest.Job(T, v)); err != nil {
		t.Fatal(err)
	}
	if n := len(h.AI.Transcribed()); n < 5 {
		t.Errorf("%d calls for 50 s with 10 s clips", n)
	}
	for _, s := range transcript(t, h, v).Segments {
		if s.EndMS-s.StartMS > 10000 {
			t.Errorf("segment %+v is longer than the model accepts", s)
		}
	}
}

func TestTranscribeResumesAfterBudgetRunsOut(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	h.AI.Limit = map[ai.Role]ai.Limits{ai.RoleASR: {ASRMaxClipSeconds: 30}}
	h.AI.FailTranscribe = func(n int) error {
		if n == 3 {
			return ai.ErrBudget
		}
		return nil
	}
	_, v := addProbed(t, h, "fala.m4a", speech(t), audioProbe)
	if err := h.Transcribe(context.Background(), ingesttest.Job(T, v)); err == nil {
		t.Fatal("the job must park when the budget runs out")
	}
	if s := runState(t, h, v, T); s.State != pipeline.WaitingBudget || s.Reason != "budget:asr" {
		t.Errorf("transcribe = %+v", s)
	}
	third := h.AI.Transcribed()[2]

	h.AI.Reset()
	h.AI.FailTranscribe = nil
	if err := h.Transcribe(context.Background(), ingesttest.Job(T, v)); err != nil {
		t.Fatal(err)
	}
	if got := h.AI.Transcribed(); len(got) != 1 || got[0] != third {
		t.Errorf("the second run sent %d windows; want only the third one again", len(got))
	}
	if segs := transcript(t, h, v).Segments; len(segs) != 3 {
		t.Errorf("segments after resuming = %+v", segs)
	}
}

func TestTranscribeWithoutASRParksBeforeDecoding(t *testing.T) {
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	h.AI.State = map[ai.Role]ai.RoleStatus{ai.RoleASR: {Role: ai.RoleASR}}
	_, v := addProbed(t, h, "x.mp3", []byte("not audio: decoding it would fail"), pipeline.Probe{MediaKind: "audio", MIME: "audio/mpeg", HasAudio: true})
	if err := h.Transcribe(context.Background(), ingesttest.Job(T, v)); err == nil {
		t.Fatal("want the park error")
	}
	if s := runState(t, h, v, T); s.State != pipeline.NoModel || s.Reason != "nomodel:asr" {
		t.Errorf("transcribe = %+v", s)
	}
	if n := len(h.AI.Transcribed()); n != 0 {
		t.Errorf("%d transcription calls without a model", n)
	}
}

func TestTranscribeGarbageAudioFails(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	_, v := addProbed(t, h, "x.mp3", []byte("this is not audio at all"), pipeline.Probe{MediaKind: "audio", MIME: "audio/mpeg", HasAudio: true})
	if err := h.Transcribe(context.Background(), ingesttest.Job(T, v)); err != nil {
		t.Fatalf("an unparseable file must not be retried: %v", err)
	}
	if s := runState(t, h, v, T); s.State != pipeline.Failed || s.Reason != "unparseable" {
		t.Errorf("transcribe = %+v", s)
	}
	if got := h.Queue.Kinds(); !slices.Equal(got, []string{C, A}) {
		t.Errorf("enqueued %v", got)
	}
}

func TestTranscribeNoteStoresTranscriptAndSchedulesAnalyze(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	h.AI.Limit = map[ai.Role]ai.Limits{ai.RoleASR: {ASRMaxClipSeconds: 30}}
	node, _ := h.Env.AddFile(t, "contrato.pdf", []byte("%PDF"))
	dir := t.TempDir()
	path := samples.Audio(t, dir, "memo.m4a", 3)
	raw, _ := os.ReadFile(path)

	// The window the job will send: same decoding, one window for 3 s.
	a, err := extract.Tools{}.DecodeAudio(ctx, path, filepath.Join(dir, "full.wav"), 10*time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	ws := extract.PlanAudioWindows(a.DurationMS, a.Silences, extract.DefaultClipMS)
	if len(ws) != 1 {
		t.Fatalf("windows = %v", ws)
	}
	if err := extract.CutWAV(a.WAVPath, filepath.Join(dir, "w.wav"), ws[0]); err != nil {
		t.Fatal(err)
	}
	w, _ := os.ReadFile(filepath.Join(dir, "w.wav"))
	sum := sha256.Sum256(w)
	h.Env.Fake.ScriptAudio(hex.EncodeToString(sum[:]), "lembrar de renegociar o reajuste")

	n, err := h.Notes.CreateVoice(ctx, h.Env.Principal, node.ID, bytes.NewReader(raw), "", "pt")
	if err != nil {
		t.Fatal(err)
	}
	if job, ok := h.Queue.Last(pipeline.JobNoteTranscribe); !ok || job.UniqueKey != n.ID.String() || job.Priority != jobs.PriorityInteractive {
		t.Fatalf("note_transcribe enqueue = %+v, %v", job, ok)
	}
	h.Queue.Reset()
	if err := h.TranscribeNote(ctx, ingesttest.NoteJob(n.ID)); err != nil {
		t.Fatal(err)
	}
	got, _, _ := h.Notes.Get(ctx, n.ID)
	if got.Text != "lembrar de renegociar o reajuste" || got.TranscriptStatus != notes.TranscriptDone {
		t.Errorf("note = %+v", got)
	}
	if a, ok := h.Queue.Last(A); !ok || a.Priority != jobs.PriorityInteractive {
		t.Errorf("a new transcript must schedule analyze: %+v %v", a, ok)
	}
}

func TestTranscribeNoteSkipsATranscriptTheUserTyped(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	node, _ := h.Env.AddFile(t, "a.pdf", []byte("%PDF"))
	raw := recording(t, "memo.wav", 2)
	n, _ := h.Notes.CreateVoice(ctx, h.Env.Principal, node.ID, bytes.NewReader(raw), "audio/wav", "")
	if _, err := h.Notes.Update(ctx, h.Env.Principal, n.ID, "já corrigido"); err != nil {
		t.Fatal(err)
	}
	if err := h.TranscribeNote(ctx, ingesttest.NoteJob(n.ID)); err != nil {
		t.Fatal(err)
	}
	if got, _, _ := h.Notes.Get(ctx, n.ID); got.Text != "já corrigido" || len(h.AI.Transcribed()) != 0 {
		t.Errorf("note = %+v after %d transcriptions", got, len(h.AI.Transcribed()))
	}
}

func TestTranscribeNoteWithoutASRStaysNoModel(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	h.AI.State = map[ai.Role]ai.RoleStatus{ai.RoleASR: {Role: ai.RoleASR}}
	node, _ := h.Env.AddFile(t, "a.pdf", []byte("%PDF"))
	raw := recording(t, "memo.wav", 2)
	n, _ := h.Notes.CreateVoice(ctx, h.Env.Principal, node.ID, bytes.NewReader(raw), "audio/wav", "")
	if err := h.TranscribeNote(ctx, ingesttest.NoteJob(n.ID)); err == nil {
		t.Fatal("want the park error")
	}
	if got, _, _ := h.Notes.Get(ctx, n.ID); got.TranscriptStatus != notes.TranscriptNoModel || len(h.AI.Transcribed()) != 0 {
		t.Errorf("note = %+v", got)
	}
}

func TestTranscribeParksWhileTheModelIsDown(t *testing.T) {
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	h.AI.State = map[ai.Role]ai.RoleStatus{ai.RoleASR: {Role: ai.RoleASR, Bound: true}}
	_, v := addProbed(t, h, "x.mp3", []byte("not audio: decoding it would fail"), pipeline.Probe{MediaKind: "audio", MIME: "audio/mpeg", HasAudio: true})
	if err := h.Transcribe(context.Background(), ingesttest.Job(T, v)); err == nil {
		t.Fatal("want the park error")
	}
	if s := runState(t, h, v, T); s.State != pipeline.WaitingModel || s.Reason != "model:asr" {
		t.Errorf("transcribe = %+v, want waiting_model before any decoding", s)
	}
}

func TestNotesWithoutAHintUseTheSpaceLanguage(t *testing.T) {
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	node, _ := h.Env.AddFile(t, "a.pdf", []byte("%PDF"))
	tag, err := h.Env.Files.MetadataLanguage(context.Background(), h.Env.SpaceID)
	if err != nil || tag != "pt-BR" {
		t.Fatalf("the test space speaks %q (%v), want pt-BR", tag, err)
	}
	if got := pipeline.SpaceLanguage(h.Ingest, context.Background(), node.ID); got != "pt" {
		t.Errorf("hint = %q, want the primary subtag pt", got)
	}
}

func TestTranscribeNoteFailsOnTheLastAttempt(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	h.AI.FailTranscribe = func(int) error { return errors.New("asr: 500 internal error") }
	node, _ := h.Env.AddFile(t, "a.pdf", []byte("%PDF"))
	n, err := h.Notes.CreateVoice(ctx, h.Env.Principal, node.ID, bytes.NewReader(recording(t, "memo.wav", 2)), "audio/wav", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := h.TranscribeNote(ctx, ingesttest.NoteJob(n.ID)); err == nil {
		t.Fatal("attempt 1 must return the error so the queue retries")
	}
	if got, _, _ := h.Notes.Get(ctx, n.ID); got.TranscriptStatus != notes.TranscriptPending {
		t.Errorf("after attempt 1: %s, want pending", got.TranscriptStatus)
	}
	last := ingesttest.NoteJob(n.ID)
	last.Attempt = pipeline.StageKindOptions[pipeline.JobNoteTranscribe].MaxAttempts
	if err := h.TranscribeNote(ctx, last); err == nil {
		t.Fatal("the last attempt returns the error too")
	}
	if got, _, _ := h.Notes.Get(ctx, n.ID); got.TranscriptStatus != notes.TranscriptFailed {
		t.Errorf("after the last attempt: %s, want failed", got.TranscriptStatus)
	}
}

func TestTranscribeKeepsFinishedWindowsWhenOneFails(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	h.AI.Limit = map[ai.Role]ai.Limits{ai.RoleASR: {ASRMaxClipSeconds: 30}}
	h.AI.FailTranscribe = func(n int) error {
		if n >= 3 {
			return errors.New("ai: provider answered 400: audio file is too short")
		}
		return nil
	}
	_, v := addProbed(t, h, "reuniao.m4a", speech(t), audioProbe)
	last := ingesttest.Job(T, v)
	last.Attempt = pipeline.StageKindOptions[T].MaxAttempts
	if err := h.Transcribe(ctx, last); err == nil {
		t.Fatal("the failing window must fail the stage")
	}
	if s := runState(t, h, v, T); s.State != pipeline.Failed {
		t.Errorf("transcribe = %+v", s)
	}
	if segs := transcript(t, h, v).Segments; len(segs) != 2 { // windows 1 and 2 were transcribed and paid for
		t.Errorf("segments kept = %+v, want the two finished windows", segs)
	}
}

func TestSupersededTranscriptionStopsCallingTheModel(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	h.AI.Limit = map[ai.Role]ai.Limits{ai.RoleASR: {ASRMaxClipSeconds: 30}}
	_, v1 := addProbed(t, h, "aula.m4a", speech(t), audioProbe)
	h.AI.FailTranscribe = func(n int) error {
		if n == 1 {
			h.Env.AddFile(t, "aula.m4a", []byte("a new recording replaces it")) // while window 1 is out
		}
		return nil
	}
	if err := h.Transcribe(ctx, ingesttest.Job(T, v1)); err != nil {
		t.Fatal(err)
	}
	if n := len(h.AI.Transcribed()); n != 1 {
		t.Errorf("%d windows sent; after the replacement no more must go to the model", n)
	}
	if s := runState(t, h, v1, T); s.State != pipeline.Skipped || s.Reason != "superseded" {
		t.Errorf("transcribe of the replaced version = %+v", s)
	}
}

// The asr role takes an ISO 639-1 code: a note's BCP 47 hint goes as its primary subtag, and one
// with no two-letter code, or none at all, gives way to the space's metadata language (pt-BR).
func TestNoteTranscriptionSendsTheLanguageCode(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	node, _ := h.Env.AddFile(t, "a.pdf", []byte("%PDF"))
	raw := recording(t, "memo.wav", 2)
	for _, tc := range []struct{ hint, sent string }{{"es-419", "es"}, {"de_CH", "de"}, {"tlh", "pt"}, {"und", "pt"}, {"x-foo", "pt"}, {"", "pt"}} {
		n, err := h.Notes.CreateVoice(ctx, h.Env.Principal, node.ID, bytes.NewReader(raw), "audio/wav", tc.hint)
		if err != nil {
			t.Fatal(err)
		}
		if err := h.TranscribeNote(ctx, ingesttest.NoteJob(n.ID)); err != nil {
			t.Fatal(err)
		}
		if hints := h.AI.Hints(); len(hints) == 0 || hints[len(hints)-1] != tc.sent {
			t.Errorf("hint %q: the asr role got %q, want %q", tc.hint, hints, tc.sent)
		}
	}
}

// A transcription that started before the user corrected the transcript and fails on its last
// attempt leaves the note the user's, done.
func TestALateTranscriptionFailureKeepsTheCorrection(t *testing.T) {
	exttool.Require(t, "ffmpeg")
	ctx := context.Background()
	h := ingesttest.NewHarness(t, ingesttest.New(t))
	node, _ := h.Env.AddFile(t, "a.pdf", []byte("%PDF"))
	n, err := h.Notes.CreateVoice(ctx, h.Env.Principal, node.ID, bytes.NewReader(recording(t, "memo.wav", 2)), "audio/wav", "")
	if err != nil {
		t.Fatal(err)
	}
	h.AI.FailTranscribe = func(int) error {
		if _, err := h.Notes.Update(ctx, h.Env.Principal, n.ID, "corrigido pelo usuário"); err != nil {
			t.Error(err)
		}
		return errors.New("asr: the model failed")
	}
	job := ingesttest.NoteJob(n.ID)
	job.Attempt = pipeline.StageKindOptions[pipeline.JobNoteTranscribe].MaxAttempts
	_ = h.TranscribeNote(ctx, job)
	pipeline.FailedForGood(h.Ingest, ctx, job, errors.New("last attempt")) // the queue gives up on it
	if got, _, _ := h.Notes.Get(ctx, n.ID); got.TranscriptStatus != notes.TranscriptDone || got.Text != "corrigido pelo usuário" {
		t.Errorf("note = %+v, want the user's transcript, done", got)
	}
}
