// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package notes keeps the notes users attach to files: typed text, and voice recordings whose
// transcript the user can correct. Every mutation writes, appends changes.NotesChanged and runs
// the hooks in one transaction, then publishes note.updated.
//
// A recording is a blob under the guard of P02 part A: New registers a files.BlobInUse check, a
// note is inserted in the transaction of its files.Service.ClaimBlob, and a deleted note's
// recording goes through files.Service.ReleaseBlob, never blob.Store.Delete, because the same
// content can also be a file version's.
package notes

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"mime"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"golang.org/x/text/language"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/blob"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/events"
	"github.com/syvoray/sfm/server/internal/extract"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
)

type Note struct {
	ID               uuid.UUID
	NodeID           uuid.UUID
	AuthorID         uuid.UUID
	Kind             string // "text" | "voice"
	Text             string // the text, or the transcript (user-corrected when edited)
	TranscriptStatus string // "" for text; pending | done | failed | no_model for voice
	DurationMS       *int64
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

const (
	KindText          = "text"
	KindVoice         = "voice"
	TranscriptPending = "pending"
	TranscriptDone    = "done"
	TranscriptFailed  = "failed"
	TranscriptNoModel = "no_model"
	MaxTextRunes      = 20000
	MaxAudioBytes     = 200 << 20
)

// durationSlack is how far past MaxDuration a recording may probe: containers round the duration
// up (WebM/Opus reports 10008 ms for 10 s), and the apps stop recording at the limit itself.
const durationSlack = time.Second

// Page sizes of List.
const (
	defaultPage = 50
	maxPage     = 200
)

type Deps struct {
	Store       *store.Store
	Files       *files.Service
	Blobs       blob.Store
	Publish     func(events.Event)                                                // (*events.Hub).Publish
	ASRBound    func() bool                                                       // whether the asr role has a model now
	Probe       func(ctx context.Context, path string) (extract.MediaInfo, error) // extract.Tools.ProbeMedia
	MaxDuration time.Duration                                                     // SFM_NOTE_MAX_DURATION
	WorkDir     string                                                            // temporary files; "" means os.TempDir()
}

type Service struct {
	d     Deps
	hooks []func(ctx context.Context, tx pgx.Tx, c Change) error
}

// New builds the service and registers the files.BlobInUse check that keeps the recording of a
// live note out of every purge.
func New(d Deps) *Service {
	d.Files.BlobInUse(func(ctx context.Context, tx pgx.Tx, sha256 string) (bool, error) {
		return db.New(tx).NoteAudioReferenced(ctx, sha256)
	})
	return &Service{d: d}
}

// Change tells the hooks what a mutation did.
type Change struct {
	Note        Note
	SpaceID     uuid.UUID
	Deleted     bool
	TextChanged bool // the text search knows changed: set, edited, transcribed or deleted with text
	Transcribe  bool // a new voice note waits for its transcription job
}

// OnChange registers fn. It runs inside the transaction of every mutation (for a deletion, before
// the row goes); an error aborts the mutation.
func (s *Service) OnChange(fn func(ctx context.Context, tx pgx.Tx, c Change) error) {
	s.hooks = append(s.hooks, fn)
}

// API side. Reading needs AccessRead on the file, writing AccessWrite; editing or deleting also needs
// to be the author. Errors: the file's NotFound on the routes of a file, note_not_found on those of
// a note (a note of a file out of reach does not exist for the caller); not_a_file (Invalid) for a
// folder; empty_note and note_too_long (Invalid, over MaxTextRunes); audio_too_large,
// audio_unreadable, recording_too_long and invalid_language (Invalid; the hint is a BCP 47 tag);
// not_note_author (Forbidden); invalid_cursor and invalid_limit (Invalid; limit 1 to 200, 0 means
// 50).
//
// A file in the trash keeps its notes readable; writing to them is NotFound.

// List returns a page of the notes of a file, oldest first, and the cursor of the next page ("" at
// the end).
func (s *Service) List(ctx context.Context, p auth.Principal, nodeID uuid.UUID, limit int, cursor string) (page []Note, next string, err error) {
	if _, err := s.file(ctx, p, nodeID, files.AccessRead); err != nil {
		return nil, "", err
	}
	switch {
	case limit == 0:
		limit = defaultPage
	case limit < 1 || limit > maxPage:
		return nil, "", apperr.New(apperr.Invalid, "invalid_limit", fmt.Sprintf("the limit goes from 1 to %d", maxPage))
	}
	after, afterID, err := decodeCursor(cursor)
	if err != nil {
		return nil, "", err
	}
	rows, err := s.d.Store.Queries().ListNotesPage(ctx, db.ListNotesPageParams{
		NodeID: nodeID, AfterCreatedAt: after, AfterID: afterID, PageSize: int32(limit + 1),
	})
	if err != nil {
		return nil, "", fmt.Errorf("notes: list: %w", err)
	}
	if len(rows) > limit {
		rows = rows[:limit]
		next = encodeCursor(rows[limit-1])
	}
	return notesFrom(rows), next, nil
}

// ForNode returns every note of a file, oldest first, without authorization.
func (s *Service) ForNode(ctx context.Context, nodeID uuid.UUID) ([]Note, error) {
	rows, err := s.d.Store.Queries().ListNotesByNode(ctx, nodeID)
	if err != nil {
		return nil, fmt.Errorf("notes: list: %w", err)
	}
	return notesFrom(rows), nil
}

// CreateText adds a typed note, its surrounding space trimmed.
func (s *Service) CreateText(ctx context.Context, p auth.Principal, nodeID uuid.UUID, text string) (Note, error) {
	n, err := s.file(ctx, p, nodeID, files.AccessWrite)
	if err != nil {
		return Note{}, err
	}
	text, err = cleanText(text)
	if err != nil {
		return Note{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Note{}, fmt.Errorf("notes: new id: %w", err)
	}
	return s.mutate(ctx, n.SpaceID, func(_ pgx.Tx, q *db.Queries) (db.Note, Change, error) {
		row, err := q.InsertNote(ctx, db.InsertNoteParams{ID: id, NodeID: nodeID, AuthorID: p.UserID, Kind: KindText, Text: text})
		return row, Change{TextChanged: true}, err
	})
}

// CreateVoice adds a voice note. The recording is spooled to WorkDir and probed before anything is
// stored, so a refused one leaves nothing behind. The transcript starts pending when the asr role
// has a model and no_model otherwise; either way the note waits for its transcription job, which
// parks until a model is bound. languageHint, a BCP 47 tag or "", is kept in its canonical form.
func (s *Service) CreateVoice(ctx context.Context, p auth.Principal, nodeID uuid.UUID, audio io.Reader, mimeType, languageHint string) (Note, error) {
	n, err := s.file(ctx, p, nodeID, files.AccessWrite)
	if err != nil {
		return Note{}, err
	}
	hint, err := LanguageTag(languageHint)
	if err != nil {
		return Note{}, err
	}
	tmp, sha, size, err := s.spool(audio)
	if err != nil {
		return Note{}, err
	}
	defer func() { _ = os.Remove(tmp) }()

	info, err := s.d.Probe(ctx, tmp)
	switch {
	case errors.Is(err, extract.ErrUnparseable):
		return Note{}, unreadable()
	case err != nil: // ffprobe missing, a timeout, a cancelled request: not the recording's fault
		return Note{}, fmt.Errorf("notes: probe the recording: %w", err)
	case !info.HasAudio || info.DurationMS <= 0:
		return Note{}, unreadable()
	case s.d.MaxDuration > 0 && info.DurationMS > (s.d.MaxDuration+durationSlack).Milliseconds():
		return Note{}, apperr.New(apperr.Invalid, "recording_too_long", fmt.Sprintf("a voice note lasts at most %s", s.d.MaxDuration))
	}

	status := TranscriptNoModel
	if s.d.ASRBound != nil && s.d.ASRBound() {
		status = TranscriptPending
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Note{}, fmt.Errorf("notes: new id: %w", err)
	}
	duration := info.DurationMS
	params := db.InsertNoteParams{
		ID: id, NodeID: nodeID, AuthorID: p.UserID, Kind: KindVoice, AudioSha256: &sha,
		AudioMime: recordingMIME(mimeType, info.Format), AudioSize: size, DurationMs: &duration,
		TranscriptStatus: status, Language: hint,
	}
	// The blob row is committed before the content goes in, as an upload does: if what follows
	// fails, the sweep of unreferenced blobs finds the content instead of it staying forever.
	if err := s.d.Files.RegisterBlob(ctx, sha, size); err != nil {
		return Note{}, err
	}
	if err := s.put(ctx, tmp, sha, size); err != nil {
		return Note{}, err
	}
	var note Note
	for retried := false; ; retried = true {
		note, err = s.mutate(ctx, n.SpaceID, func(tx pgx.Tx, q *db.Queries) (db.Note, Change, error) {
			if err := s.d.Files.ClaimBlob(ctx, tx, sha, size); err != nil {
				return db.Note{}, Change{}, err
			}
			row, err := q.InsertNote(ctx, params)
			return row, Change{Transcribe: true}, err
		})
		if !errors.Is(err, files.ErrBlobMissing) || retried {
			break
		}
		// A purge released the same content between the Put and the claim: register and store it
		// again, so that a second failure still leaves the sweep a row to find the content by.
		if err := s.d.Files.RegisterBlob(ctx, sha, size); err != nil {
			return Note{}, err
		}
		if err := s.put(ctx, tmp, sha, size); err != nil {
			return Note{}, err
		}
	}
	if err != nil {
		// Nothing refers to the recording: release it now rather than at the next sweep.
		_, _ = s.d.Files.ReleaseBlob(context.WithoutCancel(ctx), sha)
		return Note{}, err
	}
	return note, nil
}

// Update replaces the text of a note; on a voice note the transcript becomes the user's, done, and
// no later transcription replaces it.
func (s *Service) Update(ctx context.Context, p auth.Principal, noteID uuid.UUID, text string) (Note, error) {
	_, n, err := s.own(ctx, p, noteID)
	if err != nil {
		return Note{}, err
	}
	text, err = cleanText(text)
	if err != nil {
		return Note{}, err
	}
	return s.mutate(ctx, n.SpaceID, func(_ pgx.Tx, q *db.Queries) (db.Note, Change, error) {
		row, err := q.UpdateNoteText(ctx, db.UpdateNoteTextParams{ID: noteID, Text: text})
		return row, Change{TextChanged: true}, err
	})
}

// Delete removes a note. The hooks run before the row goes (P06 needs the chunks_changed entry a
// hook writes, and ON DELETE CASCADE would drop the chunks without it); a voice note's recording is
// released after the commit.
func (s *Service) Delete(ctx context.Context, p auth.Principal, noteID uuid.UUID) error {
	_, n, err := s.own(ctx, p, noteID)
	if err != nil {
		return err
	}
	var c Change
	var recording *string
	err = s.d.Store.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		row, err := q.LockNote(ctx, noteID) // the note as it is now, held until the end
		if errors.Is(err, pgx.ErrNoRows) {
			return noteNotFound()
		}
		if err != nil {
			return fmt.Errorf("notes: lock: %w", err)
		}
		c = Change{Note: noteFrom(row), SpaceID: n.SpaceID, Deleted: true, TextChanged: row.Text != ""}
		recording = row.AudioSha256
		if err := s.runHooks(ctx, tx, c); err != nil {
			return err
		}
		if _, err := q.DeleteNote(ctx, noteID); err != nil {
			return fmt.Errorf("notes: delete: %w", err)
		}
		_, err = changes.Append(ctx, tx, n.SpaceID, row.NodeID, changes.NotesChanged)
		return err
	})
	if err != nil {
		return err
	}
	if recording != nil {
		// A release that fails here is redone by the sweep of unreferenced blobs in PurgeExpired.
		_, _ = s.d.Files.ReleaseBlob(context.WithoutCancel(ctx), *recording)
	}
	s.publish(c)
	return nil
}

// Audio opens the recording of a voice note the principal can read. modTime is when the note was
// made: the recording never changes, while updated_at moves with the transcript.
func (s *Service) Audio(ctx context.Context, p auth.Principal, noteID uuid.UUID) (rc io.ReadSeekCloser, mimeType string, modTime time.Time, err error) {
	row, err := s.row(ctx, noteID)
	if err != nil {
		return nil, "", time.Time{}, err
	}
	if _, err := s.file(ctx, p, row.NodeID, files.AccessRead); err != nil {
		return nil, "", time.Time{}, hidden(err)
	}
	if row.AudioSha256 == nil {
		return nil, "", time.Time{}, apperr.New(apperr.NotFound, "note_not_found", "the note has no recording")
	}
	rc, err = s.d.Blobs.Open(ctx, *row.AudioSha256)
	if err != nil {
		return nil, "", time.Time{}, fmt.Errorf("notes: open the recording: %w", err)
	}
	return rc, row.AudioMime, row.CreatedAt, nil
}

// Job side, without authorization.

// Get returns a note; found is false when it does not exist.
func (s *Service) Get(ctx context.Context, noteID uuid.UUID) (Note, bool, error) {
	row, err := s.row(ctx, noteID)
	var ae *apperr.Error
	if errors.As(err, &ae) && ae.Code == "note_not_found" {
		return Note{}, false, nil
	}
	if err != nil {
		return Note{}, false, err
	}
	return noteFrom(row), true, nil
}

// Recording gives a local path to a voice note's audio and the language hint stored with it.
func (s *Service) Recording(ctx context.Context, noteID uuid.UUID) (path, languageHint string, cleanup func(), err error) {
	row, err := s.row(ctx, noteID)
	if err != nil {
		return "", "", nil, err
	}
	if row.AudioSha256 == nil {
		return "", "", nil, fmt.Errorf("notes: note %s has no recording", noteID)
	}
	path, cleanup, err = s.d.Blobs.LocalPath(ctx, *row.AudioSha256)
	if err != nil {
		return "", "", nil, fmt.Errorf("notes: recording of %s: %w", noteID, err)
	}
	return path, row.Language, cleanup, nil
}

// SetTranscript stores a finished transcription; a transcript the user corrected is kept.
func (s *Service) SetTranscript(ctx context.Context, noteID uuid.UUID, text, language string) (Note, error) {
	return s.mutate(ctx, uuid.Nil, func(_ pgx.Tx, q *db.Queries) (db.Note, Change, error) {
		row, err := q.SetNoteTranscript(ctx, db.SetNoteTranscriptParams{ID: noteID, Text: strings.TrimSpace(text), Language: language})
		return row, Change{TextChanged: !row.TextEdited}, err
	})
}

// SetTranscriptStatus moves the transcript of a voice note to status. A transcript the user
// corrected stays done (a transcription that started before the correction can end later, failed),
// and a note already in status is left alone: neither writes, logs a change or publishes.
func (s *Service) SetTranscriptStatus(ctx context.Context, noteID uuid.UUID, status string) (Note, error) {
	switch status {
	case TranscriptPending, TranscriptDone, TranscriptFailed, TranscriptNoModel:
	default:
		return Note{}, fmt.Errorf("notes: %q is not a transcript status", status)
	}
	return s.mutate(ctx, uuid.Nil, func(_ pgx.Tx, q *db.Queries) (db.Note, Change, error) {
		row, err := q.LockNote(ctx, noteID)
		switch {
		case err != nil:
			return db.Note{}, Change{}, err
		case row.Kind != KindVoice:
			return db.Note{}, Change{}, pgx.ErrNoRows
		case row.TextEdited || row.TranscriptStatus == status:
			return row, Change{}, errUnchanged
		}
		row, err = q.SetNoteTranscriptStatus(ctx, db.SetNoteTranscriptStatusParams{ID: noteID, TranscriptStatus: status})
		return row, Change{}, err
	})
}

// errUnchanged tells mutate that write changed nothing: no change log entry, hooks or event.
var errUnchanged = errors.New("notes: nothing to change")

// mutate runs write in a transaction with the change log entry and the hooks, then publishes.
// write returns the row after the write and what changed; no row is note_not_found, and
// errUnchanged returns the row as it is. spaceID is the file's space, or uuid.Nil to read it in the
// transaction.
func (s *Service) mutate(ctx context.Context, spaceID uuid.UUID, write func(tx pgx.Tx, q *db.Queries) (db.Note, Change, error)) (Note, error) {
	var c Change
	unchanged := false
	err := s.d.Store.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		row, change, err := write(tx, q)
		if errors.Is(err, pgx.ErrNoRows) {
			return noteNotFound()
		}
		if errors.Is(err, errUnchanged) {
			c.Note, unchanged = noteFrom(row), true
			return nil
		}
		if err != nil {
			return err
		}
		space := spaceID
		if space == uuid.Nil {
			node, err := q.GetNode(ctx, row.NodeID)
			if err != nil {
				return fmt.Errorf("notes: the note's file: %w", err)
			}
			space = node.SpaceID
		}
		c = change
		c.Note, c.SpaceID = noteFrom(row), space
		if _, err := changes.Append(ctx, tx, space, row.NodeID, changes.NotesChanged); err != nil {
			return err
		}
		return s.runHooks(ctx, tx, c)
	})
	if err != nil {
		return Note{}, err
	}
	if !unchanged {
		s.publish(c)
	}
	return c.Note, nil
}

func (s *Service) runHooks(ctx context.Context, tx pgx.Tx, c Change) error {
	for _, fn := range s.hooks {
		if err := fn(ctx, tx, c); err != nil {
			return err
		}
	}
	return nil
}

// publish tells the members of the space, after the commit.
func (s *Service) publish(c Change) {
	if s.d.Publish == nil {
		return
	}
	space := c.SpaceID
	s.d.Publish(events.Event{Type: "note.updated", SpaceID: &space, Data: map[string]any{
		"node_id": c.Note.NodeID, "note_id": c.Note.ID, "transcript_status": c.Note.TranscriptStatus,
	}})
}

// file authorizes p on the file nodeID. A write on a file in the trash is the file's NotFound, as
// in package files.
func (s *Service) file(ctx context.Context, p auth.Principal, nodeID uuid.UUID, need files.Access) (files.Node, error) {
	n, err := s.d.Files.Authorize(ctx, p, nodeID, need)
	if err != nil {
		return files.Node{}, err
	}
	if need == files.AccessWrite && n.TrashedAt != nil {
		return files.Node{}, apperr.New(apperr.NotFound, "node_not_found", "no such file or folder")
	}
	if n.Kind != files.KindFile {
		return files.Node{}, apperr.New(apperr.Invalid, "not_a_file", "notes belong to files, not folders")
	}
	return n, nil
}

// own reads a note p may change: its file writable by p, and p its author.
func (s *Service) own(ctx context.Context, p auth.Principal, noteID uuid.UUID) (db.Note, files.Node, error) {
	row, err := s.row(ctx, noteID)
	if err != nil {
		return db.Note{}, files.Node{}, err
	}
	n, err := s.file(ctx, p, row.NodeID, files.AccessWrite)
	if err != nil {
		return db.Note{}, files.Node{}, hidden(err)
	}
	if row.AuthorID != p.UserID {
		return db.Note{}, files.Node{}, apperr.New(apperr.Forbidden, "not_note_author", "only the author changes a note")
	}
	return row, n, nil
}

func (s *Service) row(ctx context.Context, noteID uuid.UUID) (db.Note, error) {
	row, err := s.d.Store.Queries().GetNote(ctx, noteID)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Note{}, noteNotFound()
	}
	if err != nil {
		return db.Note{}, fmt.Errorf("notes: get: %w", err)
	}
	return row, nil
}

// spool copies a recording to a file in WorkDir, hashing it on the way; one over MaxAudioBytes is
// refused.
func (s *Service) spool(audio io.Reader) (path, sha string, size int64, err error) {
	dir := s.d.WorkDir
	if dir == "" {
		dir = os.TempDir()
	}
	f, err := os.CreateTemp(dir, "sfm-note-*")
	if err != nil {
		return "", "", 0, fmt.Errorf("notes: spool the recording: %w", err)
	}
	h := sha256.New()
	size, err = io.Copy(io.MultiWriter(f, h), io.LimitReader(audio, MaxAudioBytes+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	switch {
	case err != nil:
		err = fmt.Errorf("notes: read the recording: %w", err)
	case size > MaxAudioBytes:
		err = apperr.New(apperr.Invalid, "audio_too_large", fmt.Sprintf("a recording has at most %d MiB", MaxAudioBytes>>20))
	}
	if err != nil {
		_ = os.Remove(f.Name())
		return "", "", 0, err
	}
	return f.Name(), hex.EncodeToString(h.Sum(nil)), size, nil
}

// put stores the spooled recording in the blob store.
func (s *Service) put(ctx context.Context, path, sha string, size int64) error {
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("notes: reopen the recording: %w", err)
	}
	defer func() { _ = f.Close() }()
	got, n, err := s.d.Blobs.Put(ctx, f)
	if err != nil {
		return fmt.Errorf("notes: store the recording: %w", err)
	}
	if got != sha || n != size {
		return errors.New("notes: the stored recording is not the one received")
	}
	return nil
}

// formatMIME names the MIME type of ffprobe's format_name.
var formatMIME = map[string]string{
	"mov,mp4,m4a,3gp,3g2,mj2": "audio/mp4",
	"wav":                     "audio/wav",
	"mp3":                     "audio/mpeg",
	"ogg":                     "audio/ogg",
	"matroska,webm":           "audio/webm",
	"aac":                     "audio/aac",
	"flac":                    "audio/flac",
}

// recordingMIME is the client's type when it is audio/* (without parameters), else ffprobe's.
func recordingMIME(sent, format string) string {
	if mt, _, err := mime.ParseMediaType(sent); err == nil && strings.HasPrefix(mt, "audio/") {
		return mt
	}
	if m, ok := formatMIME[format]; ok {
		return m
	}
	return "application/octet-stream"
}

// cleanText trims a note's text (NUL characters, which Postgres refuses, go too) and checks it.
func cleanText(text string) (string, error) {
	text = strings.TrimSpace(strings.ReplaceAll(text, "\x00", ""))
	if text == "" {
		return "", apperr.New(apperr.Invalid, "empty_note", "the note has no text")
	}
	if utf8.RuneCountInString(text) > MaxTextRunes {
		return "", apperr.New(apperr.Invalid, "note_too_long", fmt.Sprintf("a note has at most %d characters", MaxTextRunes))
	}
	return text, nil
}

func noteNotFound() error { return apperr.New(apperr.NotFound, "note_not_found", "no such note") }

// hidden is the answer of a note's route when its file is out of reach (not the caller's, read
// only, or in the trash): note_not_found, the code of a note that does not exist, so that the
// route tells nobody which note ids exist.
func hidden(err error) error {
	var ae *apperr.Error
	if errors.As(err, &ae) && ae.Kind == apperr.NotFound {
		return noteNotFound()
	}
	return err
}

// LanguageTag is the canonical form of a voice note's language hint, a BCP 47 tag ("pt_br" is
// "pt-BR"); "" stays "". Anything else, NUL and invalid UTF-8 included, is invalid_language.
func LanguageTag(hint string) (string, error) {
	hint = strings.TrimSpace(hint)
	if hint == "" {
		return "", nil
	}
	t, err := language.Parse(hint)
	if err != nil {
		return "", apperr.New(apperr.Invalid, "invalid_language", "the language is a BCP 47 tag, such as pt-BR")
	}
	return t.String(), nil
}

func unreadable() error {
	return apperr.New(apperr.Invalid, "audio_unreadable", "the recording is not audio this server can read")
}

func noteFrom(r db.Note) Note {
	return Note{
		ID: r.ID, NodeID: r.NodeID, AuthorID: r.AuthorID, Kind: r.Kind, Text: r.Text,
		TranscriptStatus: r.TranscriptStatus, DurationMS: r.DurationMs, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt,
	}
}

func notesFrom(rows []db.Note) []Note {
	out := make([]Note, len(rows))
	for i, r := range rows {
		out[i] = noteFrom(r)
	}
	return out
}
