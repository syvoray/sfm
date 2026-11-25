// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package notes_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/blob"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/events"
	"github.com/syvoray/sfm/server/internal/extract"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/notes"
	"github.com/syvoray/sfm/server/internal/store/db"
	"github.com/syvoray/sfm/server/internal/testutil/exttool"
	"github.com/syvoray/sfm/server/internal/testutil/ingesttest"
	"github.com/syvoray/sfm/server/internal/testutil/samples"
)

type recorder struct {
	mu      sync.Mutex
	changes []notes.Change
	events  []events.Event
	rowLive []bool // for deletions: whether the note row still existed when the hook ran
}

func newService(t *testing.T, env *ingesttest.Env, asrBound bool, maxDuration time.Duration) (*notes.Service, *recorder) {
	t.Helper()
	rec := &recorder{}
	svc := notes.New(notes.Deps{
		Store: env.Store, Files: env.Files, Blobs: env.Blobs,
		Publish:     func(e events.Event) { rec.mu.Lock(); rec.events = append(rec.events, e); rec.mu.Unlock() },
		ASRBound:    func() bool { return asrBound },
		Probe:       extract.Tools{}.ProbeMedia,
		MaxDuration: maxDuration,
	})
	svc.OnChange(func(ctx context.Context, tx pgx.Tx, c notes.Change) error {
		rec.mu.Lock()
		defer rec.mu.Unlock()
		rec.changes = append(rec.changes, c)
		if c.Deleted {
			_, err := db.New(tx).GetNote(ctx, c.Note.ID)
			rec.rowLive = append(rec.rowLive, err == nil)
		}
		return nil
	})
	return svc, rec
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

func code(err error) string {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		return string(ae.Kind) + "/" + ae.Code
	}
	return fmt.Sprint(err)
}

func TestCreateTextNotesAndListThem(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	svc, rec := newService(t, env, true, 10*time.Minute)
	node, _ := env.AddFile(t, "contrato.pdf", []byte("%PDF"))
	head := env.ChangeHead(t)
	for _, text := range []string{"primeira", "segunda", "terceira"} {
		n, err := svc.CreateText(ctx, env.Principal, node.ID, "  "+text+" \n")
		if err != nil || n.Text != text || n.Kind != notes.KindText || n.TranscriptStatus != "" || n.AuthorID != env.UserID {
			t.Fatalf("note = %+v, %v", n, err)
		}
	}
	page, next, err := svc.List(ctx, env.Principal, node.ID, 2, "")
	if err != nil || len(page) != 2 || page[0].Text != "primeira" || page[1].Text != "segunda" || next == "" {
		t.Fatalf("first page = %+v next=%q err=%v", page, next, err)
	}
	page, next, err = svc.List(ctx, env.Principal, node.ID, 2, next)
	if err != nil || len(page) != 1 || page[0].Text != "terceira" || next != "" {
		t.Fatalf("second page = %+v next=%q err=%v", page, next, err)
	}
	if all, _ := svc.ForNode(ctx, node.ID); len(all) != 3 {
		t.Errorf("ForNode = %d notes", len(all))
	}
	if len(rec.changes) != 3 || !rec.changes[0].TextChanged || rec.changes[0].Transcribe || rec.changes[0].SpaceID != env.SpaceID {
		t.Errorf("hook calls = %+v", rec.changes)
	}
	if len(rec.events) != 3 || rec.events[0].Type != "note.updated" || rec.events[0].SpaceID == nil || *rec.events[0].SpaceID != env.SpaceID {
		t.Errorf("events = %+v", rec.events)
	}
	if log := env.ChangesSince(t, head); len(log) != 3 || log[0].Op != changes.NotesChanged {
		t.Errorf("change log = %+v", log)
	}
	if _, _, err := svc.List(ctx, env.Principal, node.ID, 2, "not-a-cursor"); code(err) != "invalid/invalid_cursor" {
		t.Errorf("bad cursor: %v", err)
	}
	if _, _, err := svc.List(ctx, env.Principal, node.ID, 201, ""); code(err) != "invalid/invalid_limit" {
		t.Errorf("limit 201: %v", err)
	}
}

func TestCreateTextNoteValidation(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	svc, _ := newService(t, env, true, 10*time.Minute)
	node, _ := env.AddFile(t, "a.txt", []byte("a"))
	cases := []struct {
		node uuid.UUID
		p    auth.Principal
		text string
		kind apperr.Kind
		code string // "" accepts any code (the file's NotFound comes from files.Authorize)
	}{
		{node.ID, env.Principal, " \n\t", apperr.Invalid, "empty_note"},
		{node.ID, env.Principal, strings.Repeat("é", notes.MaxTextRunes+1), apperr.Invalid, "note_too_long"},
		{env.Root.ID, env.Principal, "a folder", apperr.Invalid, "not_a_file"},
		{node.ID, env.NewUser(t, "stranger@example.com"), "hi", apperr.NotFound, ""},
	}
	for _, tc := range cases {
		_, err := svc.CreateText(ctx, tc.p, tc.node, tc.text)
		var ae *apperr.Error
		if !errors.As(err, &ae) || ae.Kind != tc.kind || (tc.code != "" && ae.Code != tc.code) {
			t.Errorf("%.20q: err = %s, want %s/%s", tc.text, code(err), tc.kind, tc.code)
		}
	}
}

func TestCreateVoiceNoteKeepsTheRecording(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	svc, rec := newService(t, env, true, 10*time.Minute)
	node, _ := env.AddFile(t, "reuniao.pdf", []byte("%PDF"))
	raw := recording(t, "memo.m4a", 3)

	n, err := svc.CreateVoice(ctx, env.Principal, node.ID, bytes.NewReader(raw), "", "pt")
	if err != nil {
		t.Fatal(err)
	}
	if n.Kind != notes.KindVoice || n.TranscriptStatus != notes.TranscriptPending || n.Text != "" ||
		n.DurationMS == nil || *n.DurationMS < 2900 || *n.DurationMS > 3100 {
		t.Errorf("note = %+v", n)
	}
	rc, mime, _, err := svc.Audio(ctx, env.Principal, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	got, _ := io.ReadAll(rc)
	_ = rc.Close()
	if !bytes.Equal(got, raw) || mime != "audio/mp4" {
		t.Errorf("recording: %d bytes (want %d), mime %q", len(got), len(raw), mime)
	}
	if c := rec.changes[len(rec.changes)-1]; !c.Transcribe || c.TextChanged {
		t.Errorf("hook change = %+v, want Transcribe and no text change", c)
	}
	_, hint, cleanup, err := svc.Recording(ctx, n.ID)
	if err != nil || hint != "pt" {
		t.Errorf("Recording hint = %q, %v", hint, err)
	}
	cleanup()
}

func TestCreateVoiceNoteWithoutASRIsNoModel(t *testing.T) {
	env := ingesttest.New(t)
	svc, _ := newService(t, env, false, 10*time.Minute)
	node, _ := env.AddFile(t, "a.pdf", []byte("%PDF"))
	raw := recording(t, "memo.wav", 2)
	n, err := svc.CreateVoice(context.Background(), env.Principal, node.ID, bytes.NewReader(raw), "audio/wav", "")
	if err != nil || n.TranscriptStatus != notes.TranscriptNoModel {
		t.Errorf("note = %+v, %v", n, err)
	}
}

func TestCreateVoiceRejectsBadRecordings(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	svc, _ := newService(t, env, true, 2*time.Second)
	node, _ := env.AddFile(t, "a.pdf", []byte("%PDF"))
	long := recording(t, "long.m4a", 4) // past the limit and its second of slack
	for _, tc := range []struct {
		raw  []byte
		want string
	}{
		{[]byte("this is not audio, just text"), "invalid/audio_unreadable"},
		{long, "invalid/recording_too_long"},
	} {
		_, err := svc.CreateVoice(ctx, env.Principal, node.ID, bytes.NewReader(tc.raw), "audio/mp4", "")
		if code(err) != tc.want {
			t.Errorf("err = %s, want %s", code(err), tc.want)
		}
		sum := sha256.Sum256(tc.raw)
		if _, found, _ := env.Blobs.Stat(ctx, hex.EncodeToString(sum[:])); found {
			t.Errorf("%s: the refused recording is still in the blob store", tc.want)
		}
	}
}

func TestOnlyTheAuthorEditsANote(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	svc, _ := newService(t, env, true, 10*time.Minute)
	node, _ := env.AddFile(t, "a.txt", []byte("a"))
	stranger := env.NewUser(t, "stranger@example.com")

	foreignID, _ := uuid.NewV7()
	err := env.Store.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		_, err := q.InsertNote(ctx, db.InsertNoteParams{ID: foreignID, NodeID: node.ID, AuthorID: stranger.UserID, Kind: "text", Text: "not yours"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Update(ctx, env.Principal, foreignID, "mine now"); code(err) != "forbidden/not_note_author" {
		t.Errorf("editing someone else's note: %s", code(err))
	}
	if err := svc.Delete(ctx, env.Principal, foreignID); code(err) != "forbidden/not_note_author" {
		t.Errorf("deleting someone else's note: %s", code(err))
	}
	own, _ := svc.CreateText(ctx, env.Principal, node.ID, "draft")
	// A note of a file out of reach answers as a note that does not exist.
	if _, err := svc.Update(ctx, stranger, own.ID, "hijack"); code(err) != "not_found/note_not_found" {
		t.Errorf("update by a user without access: %s", code(err))
	}
	if err := svc.Delete(ctx, stranger, own.ID); code(err) != "not_found/note_not_found" {
		t.Errorf("delete by a user without access: %s", code(err))
	}
	if _, err := svc.Update(ctx, stranger, uuid.Must(uuid.NewV7()), "x"); code(err) != "not_found/note_not_found" {
		t.Errorf("a note that does not exist: %s", code(err))
	}
	if n, err := svc.Update(ctx, env.Principal, own.ID, "final"); err != nil || n.Text != "final" {
		t.Errorf("own edit = %+v, %v", n, err)
	}
}

func TestEditedTranscriptSurvivesLateTranscription(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	svc, _ := newService(t, env, true, 10*time.Minute)
	node, _ := env.AddFile(t, "a.pdf", []byte("%PDF"))
	raw := recording(t, "memo.wav", 2)
	n, _ := svc.CreateVoice(ctx, env.Principal, node.ID, bytes.NewReader(raw), "audio/wav", "")
	if e, err := svc.Update(ctx, env.Principal, n.ID, "lembrar de renegociar o reajuste"); err != nil || e.TranscriptStatus != notes.TranscriptDone {
		t.Fatalf("edit = %+v, %v", e, err)
	}
	got, err := svc.SetTranscript(ctx, n.ID, "machine words", "pt")
	if err != nil || got.Text != "lembrar de renegociar o reajuste" || got.TranscriptStatus != notes.TranscriptDone {
		t.Errorf("after the late transcription: %+v, %v", got, err)
	}
}

func TestDeleteVoiceNote(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	svc, rec := newService(t, env, true, 10*time.Minute)
	node, _ := env.AddFile(t, "a.pdf", []byte("%PDF"))
	raw := recording(t, "memo.wav", 2)
	n, _ := svc.CreateVoice(ctx, env.Principal, node.ID, bytes.NewReader(raw), "audio/wav", "")
	if _, err := svc.SetTranscript(ctx, n.ID, "some words", "en"); err != nil {
		t.Fatal(err)
	}
	head := env.ChangeHead(t)

	if err := svc.Delete(ctx, env.Principal, n.ID); err != nil {
		t.Fatal(err)
	}
	last := rec.changes[len(rec.changes)-1]
	if !last.Deleted || !last.TextChanged || len(rec.rowLive) != 1 || !rec.rowLive[0] {
		t.Errorf("hook = %+v rowLive=%v; it must run before the row goes", last, rec.rowLive)
	}
	if _, found, _ := svc.Get(ctx, n.ID); found {
		t.Error("the note is still there")
	}
	if _, _, _, err := svc.Audio(ctx, env.Principal, n.ID); !strings.HasPrefix(code(err), "not_found/") {
		t.Errorf("audio after delete: %s", code(err))
	}
	sum := sha256.Sum256(raw)
	if _, found, _ := env.Blobs.Stat(ctx, hex.EncodeToString(sum[:])); found {
		t.Error("the recording of a deleted note is still in the blob store")
	}
	if log := env.ChangesSince(t, head); len(log) != 1 || log[0].Op != changes.NotesChanged {
		t.Errorf("change log = %+v", log)
	}
}

func TestRecordingsGoThroughTheBlobGuard(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	svc, _ := newService(t, env, true, 10*time.Minute)
	raw := recording(t, "memo.wav", 2)
	sum := sha256.Sum256(raw)
	sha := hex.EncodeToString(sum[:])
	doc, _ := env.AddFile(t, "contrato.pdf", []byte("%PDF"))
	n, err := svc.CreateVoice(ctx, env.Principal, doc.ID, bytes.NewReader(raw), "audio/wav", "")
	if err != nil {
		t.Fatal(err)
	}
	if deleted, err := env.Files.ReleaseBlob(ctx, sha); err != nil || deleted {
		t.Errorf("ReleaseBlob while a note keeps the recording = %v, %v; want false", deleted, err)
	}
	env.AddFile(t, "memo.wav", raw) // a file version with the very same content
	if err := svc.Delete(ctx, env.Principal, n.ID); err != nil {
		t.Fatal(err)
	}
	if _, found, _ := env.Blobs.Stat(ctx, sha); !found {
		t.Error("deleting the note removed content a file version still uses")
	}
}

func TestSetTranscriptStatusPublishes(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	svc, rec := newService(t, env, true, 10*time.Minute)
	node, _ := env.AddFile(t, "a.pdf", []byte("%PDF"))
	raw := recording(t, "memo.wav", 2)
	n, _ := svc.CreateVoice(ctx, env.Principal, node.ID, bytes.NewReader(raw), "audio/wav", "")
	if got, err := svc.SetTranscriptStatus(ctx, n.ID, notes.TranscriptFailed); err != nil || got.TranscriptStatus != notes.TranscriptFailed {
		t.Fatalf("status = %+v, %v", got, err)
	}
	data, _ := json.Marshal(rec.events[len(rec.events)-1].Data)
	want := fmt.Sprintf(`{"node_id":%q,"note_id":%q,"transcript_status":"failed"}`, node.ID, n.ID)
	if string(data) != want {
		t.Errorf("event data = %s, want %s", data, want)
	}
}

func TestNoModelVoiceNoteStillWaitsForItsJob(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	svc, rec := newService(t, env, false, 10*time.Minute)
	node, _ := env.AddFile(t, "a.pdf", []byte("%PDF"))
	raw := recording(t, "memo.m4a", 2)
	n, err := svc.CreateVoice(ctx, env.Principal, node.ID, bytes.NewReader(raw), "audio/mp4; codecs=mp4a.40.2", "")
	if err != nil {
		t.Fatal(err)
	}
	// The transcription job parks until a model is bound, then runs: it must be enqueued now.
	if c := rec.changes[len(rec.changes)-1]; n.TranscriptStatus != notes.TranscriptNoModel || !c.Transcribe {
		t.Errorf("note %+v, change %+v: want no_model and Transcribe", n, c)
	}
	rc, mime, _, err := svc.Audio(ctx, env.Principal, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	_ = rc.Close()
	if mime != "audio/mp4" {
		t.Errorf("mime = %q, want the client's type without parameters", mime)
	}
}

func TestProbeFailureThatIsNotTheRecordingsFault(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	svc := notes.New(notes.Deps{
		Store: env.Store, Files: env.Files, Blobs: env.Blobs, ASRBound: func() bool { return true },
		Probe: func(context.Context, string) (extract.MediaInfo, error) {
			return extract.MediaInfo{}, errors.New("toolrun: program not installed: ffprobe")
		},
		MaxDuration: time.Minute,
	})
	node, _ := env.AddFile(t, "a.pdf", []byte("%PDF"))
	raw := []byte("audio the server cannot look at right now")
	_, err := svc.CreateVoice(ctx, env.Principal, node.ID, bytes.NewReader(raw), "audio/wav", "")
	var ae *apperr.Error
	if err == nil || errors.As(err, &ae) {
		t.Errorf("err = %v, want a server error, not a client one", err)
	}
	sum := sha256.Sum256(raw)
	if _, found, _ := env.Blobs.Stat(ctx, hex.EncodeToString(sum[:])); found {
		t.Error("a recording that was never accepted is in the blob store")
	}
}

func TestTextNotesLoseNULs(t *testing.T) {
	env := ingesttest.New(t)
	svc, _ := newService(t, env, true, time.Minute)
	node, _ := env.AddFile(t, "a.txt", []byte("a"))
	if n, err := svc.CreateText(context.Background(), env.Principal, node.ID, "a\x00b"); err != nil || n.Text != "ab" {
		t.Errorf("note = %+v, %v", n, err)
	}
}

func TestNotesOfATrashedFileAreReadOnly(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	svc, _ := newService(t, env, true, time.Minute)
	node, _ := env.AddFile(t, "a.txt", []byte("a"))
	n, err := svc.CreateText(ctx, env.Principal, node.ID, "kept")
	if err != nil {
		t.Fatal(err)
	}
	if err := env.Files.Trash(ctx, env.Principal, node.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.CreateText(ctx, env.Principal, node.ID, "more"); code(err) != "not_found/node_not_found" {
		t.Errorf("create on a trashed file: %s", code(err))
	}
	if _, err := svc.Update(ctx, env.Principal, n.ID, "changed"); code(err) != "not_found/note_not_found" {
		t.Errorf("update on a trashed file: %s", code(err))
	}
	if err := svc.Delete(ctx, env.Principal, n.ID); code(err) != "not_found/note_not_found" {
		t.Errorf("delete on a trashed file: %s", code(err))
	}
	if page, _, err := svc.List(ctx, env.Principal, node.ID, 0, ""); err != nil || len(page) != 1 {
		t.Errorf("list on a trashed file = %+v, %v", page, err)
	}
}

func TestSweepIsNotStarvedByRecordings(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	svc, _ := newService(t, env, true, 10*time.Minute)
	node, _ := env.AddFile(t, "a.pdf", []byte("%PDF"))
	raw := recording(t, "memo.wav", 2)
	if _, err := svc.CreateVoice(ctx, env.Principal, node.ID, bytes.NewReader(raw), "audio/wav", ""); err != nil {
		t.Fatal(err)
	}
	// An orphan, newer than the recording: registered and stored, then nothing refers to it.
	orphan := []byte("content an interrupted upload left behind")
	sum := sha256.Sum256(orphan)
	sha := hex.EncodeToString(sum[:])
	if err := env.Files.RegisterBlob(ctx, sha, int64(len(orphan))); err != nil {
		t.Fatal(err)
	}
	if _, _, err := env.Blobs.Put(ctx, bytes.NewReader(orphan)); err != nil {
		t.Fatal(err)
	}
	if _, err := env.Files.PurgeExpired(ctx, time.Now(), 1); err != nil { // one blob per sweep
		t.Fatal(err)
	}
	if _, found, _ := env.Blobs.Stat(ctx, sha); found {
		t.Error("the orphan survived: the recording filled the sweep's page")
	}
	rsum := sha256.Sum256(raw)
	if _, found, _ := env.Blobs.Stat(ctx, hex.EncodeToString(rsum[:])); !found {
		t.Error("the sweep deleted a live note's recording")
	}
}

// The language hint is a BCP 47 tag, kept in its canonical form; anything else is refused before
// the recording is read.
func TestVoiceNoteLanguageIsABCP47Tag(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	svc, _ := newService(t, env, true, 10*time.Minute)
	node, _ := env.AddFile(t, "a.pdf", []byte("%PDF"))
	raw := recording(t, "memo.wav", 2)
	for _, tc := range []struct{ sent, kept string }{{"pt_br", "pt-BR"}, {" PT-br ", "pt-BR"}, {"", ""}, {"es-419", "es-419"}} {
		n, err := svc.CreateVoice(ctx, env.Principal, node.ID, bytes.NewReader(raw), "audio/wav", tc.sent)
		if err != nil {
			t.Fatalf("%q: %v", tc.sent, err)
		}
		_, hint, cleanup, err := svc.Recording(ctx, n.ID)
		if err != nil || hint != tc.kept {
			t.Errorf("%q kept as %q (%v), want %q", tc.sent, hint, err, tc.kept)
		}
		cleanup()
	}
	for _, sent := range []string{"pt\x00BR", "pt\xffBR", "português", "pt-BR-xx-yy-zzzzzzzzz"} {
		if _, err := svc.CreateVoice(ctx, env.Principal, node.ID, bytes.NewReader(raw), "audio/wav", sent); code(err) != "invalid/invalid_language" {
			t.Errorf("%q: %s, want invalid/invalid_language", sent, code(err))
		}
	}
}

// A recording as long as the limit the apps stop at is kept, whatever its container rounds the
// duration to (WebM/Opus probes a few milliseconds more).
func TestARecordingOfTheLimitIsKept(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	svc, _ := newService(t, env, true, 2*time.Second)
	node, _ := env.AddFile(t, "a.pdf", []byte("%PDF"))
	for _, name := range []string{"memo.webm", "memo.m4a", "memo.wav"} {
		if _, err := svc.CreateVoice(ctx, env.Principal, node.ID, bytes.NewReader(recording(t, name, 2)), "", ""); err != nil {
			t.Errorf("%s of exactly the limit: %v", name, err)
		}
	}
}

// A transcription that started before the user corrected the transcript can end later, failed:
// the note stays the user's and done. Neither that nor a status the note already has writes, logs
// a change or publishes.
func TestALateFailureKeepsTheUsersTranscript(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	svc, rec := newService(t, env, true, 10*time.Minute)
	node, _ := env.AddFile(t, "a.pdf", []byte("%PDF"))
	raw := recording(t, "memo.wav", 2)
	edited, _ := svc.CreateVoice(ctx, env.Principal, node.ID, bytes.NewReader(raw), "audio/wav", "")
	if _, err := svc.Update(ctx, env.Principal, edited.ID, "corrigido pelo usuário"); err != nil {
		t.Fatal(err)
	}
	waiting, _ := svc.CreateVoice(ctx, env.Principal, node.ID, bytes.NewReader(raw), "audio/wav", "")
	head, published := env.ChangeHead(t), len(rec.events)
	for _, status := range []string{notes.TranscriptFailed, notes.TranscriptPending, notes.TranscriptNoModel} {
		got, err := svc.SetTranscriptStatus(ctx, edited.ID, status)
		if err != nil || got.TranscriptStatus != notes.TranscriptDone || got.Text != "corrigido pelo usuário" {
			t.Errorf("%s after the correction: %+v, %v", status, got, err)
		}
	}
	if got, err := svc.SetTranscriptStatus(ctx, waiting.ID, notes.TranscriptPending); err != nil || got.TranscriptStatus != notes.TranscriptPending {
		t.Errorf("pending again: %+v, %v", got, err)
	}
	if n := len(env.ChangesSince(t, head)); n != 0 || len(rec.events) != published {
		t.Errorf("%d changes logged and %d events published for nothing", n, len(rec.events)-published)
	}
	if _, err := svc.SetTranscriptStatus(ctx, waiting.ID, notes.TranscriptFailed); err != nil || len(rec.events) != published+1 {
		t.Errorf("a real change must still publish: %v, %d events", err, len(rec.events)-published)
	}
}

// The recording never changes: its modification time is when the note was made, while updated_at
// moves with the transcript.
func TestTheRecordingIsAsOldAsItsNote(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	svc, _ := newService(t, env, true, 10*time.Minute)
	node, _ := env.AddFile(t, "a.pdf", []byte("%PDF"))
	n, err := svc.CreateVoice(ctx, env.Principal, node.ID, bytes.NewReader(recording(t, "memo.wav", 2)), "audio/wav", "")
	if err != nil {
		t.Fatal(err)
	}
	done, err := svc.SetTranscript(ctx, n.ID, "lembrar do reajuste", "pt")
	if err != nil || !done.UpdatedAt.After(n.CreatedAt) {
		t.Fatalf("transcript = %+v, %v", done, err)
	}
	rc, _, modTime, err := svc.Audio(ctx, env.Principal, n.ID)
	if err != nil {
		t.Fatal(err)
	}
	_ = rc.Close()
	if !modTime.Equal(n.CreatedAt) {
		t.Errorf("modification time %v, want the note's creation %v", modTime, n.CreatedAt)
	}
	stranger := env.NewUser(t, "stranger@example.com")
	if _, _, _, err := svc.Audio(ctx, stranger, n.ID); code(err) != "not_found/note_not_found" {
		t.Errorf("the recording of a file out of reach: %s", code(err))
	}
}

// purgingBlobs releases the content of its first Put right after storing it: the purge that can
// run between a voice note's Put and its claim.
type purgingBlobs struct {
	blob.Store
	files *files.Service
	once  sync.Once
}

func (p *purgingBlobs) Put(ctx context.Context, r io.Reader) (string, int64, error) {
	sha, n, err := p.Store.Put(ctx, r)
	if err == nil {
		p.once.Do(func() { _, err = p.files.ReleaseBlob(ctx, sha) })
	}
	return sha, n, err
}

// After a purge took the recording between its Put and its claim, the recording is registered
// again before it is stored again: when the note then fails anyway, its release finds the row and
// nothing stays in the store for good.
func TestARecordingStoredAgainIsRegisteredAgain(t *testing.T) {
	ctx := context.Background()
	env := ingesttest.New(t)
	svc := notes.New(notes.Deps{
		Store: env.Store, Files: env.Files, Blobs: &purgingBlobs{Store: env.Blobs, files: env.Files},
		ASRBound: func() bool { return true }, Probe: extract.Tools{}.ProbeMedia, MaxDuration: time.Minute,
	})
	svc.OnChange(func(context.Context, pgx.Tx, notes.Change) error { return errors.New("the hook fails") })
	node, _ := env.AddFile(t, "a.pdf", []byte("%PDF"))
	raw := recording(t, "memo.wav", 2)
	if _, err := svc.CreateVoice(ctx, env.Principal, node.ID, bytes.NewReader(raw), "audio/wav", ""); err == nil {
		t.Fatal("want the hook's error")
	}
	sum := sha256.Sum256(raw)
	if _, found, _ := env.Blobs.Stat(ctx, hex.EncodeToString(sum[:])); found {
		t.Error("the recording stays in the blob store with no row to find it by")
	}
}
