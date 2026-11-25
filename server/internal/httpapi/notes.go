// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
	"github.com/syvoray/sfm/server/internal/notes"
)

// maxLanguagePart is how much of the "language" part of a voice note is read.
const maxLanguagePart = 64

// Notes serves the note routes of the strict API. Errors are notes.Service's.
type Notes struct {
	Svc     *notes.Service
	Content *auth.ContentSigner
}

func (h Notes) caller(ctx context.Context) (auth.Principal, error) {
	if h.Svc == nil || h.Content == nil {
		return auth.Principal{}, apperr.New(apperr.Unavailable, "pipeline_unavailable", "this server runs without the ingestion pipeline")
	}
	return auth.Require(ctx)
}

func (h Notes) ListFileNotes(ctx context.Context, req gen.ListFileNotesRequestObject) (gen.ListFileNotesResponseObject, error) {
	p, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	limit := 0 // notes.Service.List takes 0 as 50
	if req.Params.Limit != nil {
		limit = int(*req.Params.Limit)
	}
	page, next, err := h.Svc.List(ctx, p, req.Id, limit, deref(req.Params.Cursor))
	if err != nil {
		return nil, err
	}
	items := make([]gen.Note, 0, len(page))
	for _, n := range page {
		items = append(items, noteToAPI(n, p.UserID, h.Content))
	}
	var cursor *string
	if next != "" {
		cursor = &next
	}
	return gen.ListFileNotes200JSONResponse{Items: items, NextCursor: cursor}, nil
}

// CreateFileNote takes JSON (a text note) or multipart (a voice note): the parts are read in order,
// a "language" part is kept as the hint (over 64 bytes it is invalid_language), and the "audio" part
// goes to CreateVoice as it streams, with the part's Content-Type. No audio part is missing_audio and
// no body at all is missing_body (Invalid).
func (h Notes) CreateFileNote(ctx context.Context, req gen.CreateFileNoteRequestObject) (gen.CreateFileNoteResponseObject, error) {
	p, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	switch {
	case req.JSONBody != nil:
		n, err := h.Svc.CreateText(ctx, p, req.Id, req.JSONBody.Text)
		if err != nil {
			return nil, err
		}
		return gen.CreateFileNote201JSONResponse(noteToAPI(n, p.UserID, h.Content)), nil
	case req.MultipartBody != nil:
		language := ""
		for {
			part, err := req.MultipartBody.NextPart()
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return nil, multipartError(err)
			}
			switch part.FormName() {
			case "language":
				b, err := io.ReadAll(io.LimitReader(part, maxLanguagePart+1))
				if err != nil {
					return nil, multipartError(err)
				}
				if len(b) > maxLanguagePart { // CreateVoice checks the tag itself
					return nil, apperr.New(apperr.Invalid, "invalid_language", "the language is a BCP 47 tag, such as pt-BR")
				}
				language = string(b)
			case "audio":
				n, err := h.Svc.CreateVoice(ctx, p, req.Id, part, part.Header.Get("Content-Type"), language)
				if err != nil {
					return nil, err
				}
				return gen.CreateFileNote201JSONResponse(noteToAPI(n, p.UserID, h.Content)), nil
			}
		}
		return nil, apperr.New(apperr.Invalid, "missing_audio", "the multipart body has no audio part")
	}
	return nil, apperr.New(apperr.Invalid, "missing_body", "send a text note as JSON or a voice note as multipart")
}

// multipartError keeps a body over the limit for the 413 of the error handler; anything else in a
// multipart body that does not parse is invalid_multipart.
func multipartError(err error) error {
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		return err
	}
	return apperr.Wrap(apperr.Invalid, "invalid_multipart", "the multipart body does not parse", err)
}

func (h Notes) UpdateNote(ctx context.Context, req gen.UpdateNoteRequestObject) (gen.UpdateNoteResponseObject, error) {
	p, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	text := ""
	if req.Body != nil {
		text = req.Body.Text
	}
	n, err := h.Svc.Update(ctx, p, req.Id, text)
	if err != nil {
		return nil, err
	}
	return gen.UpdateNote200JSONResponse(noteToAPI(n, p.UserID, h.Content)), nil
}

func (h Notes) DeleteNote(ctx context.Context, req gen.DeleteNoteRequestObject) (gen.DeleteNoteResponseObject, error) {
	p, err := h.caller(ctx)
	if err != nil {
		return nil, err
	}
	if err := h.Svc.Delete(ctx, p, req.Id); err != nil {
		return nil, err
	}
	return gen.DeleteNote204Response{}, nil
}

// noteToAPI converts a note; a voice note gets audio_url
// "/v1/notes/<id>/audio?t=<Content.Token(userID, note.NodeID, note.ID)>".
func noteToAPI(n notes.Note, userID uuid.UUID, signer *auth.ContentSigner) gen.Note {
	out := gen.Note{
		Id: n.ID, NodeId: n.NodeID, AuthorId: n.AuthorID, Kind: gen.NoteKind(n.Kind), Text: n.Text,
		CreatedAt: n.CreatedAt, UpdatedAt: n.UpdatedAt,
	}
	if n.Kind == notes.KindVoice {
		status := gen.NoteTranscriptStatus(n.TranscriptStatus)
		out.TranscriptStatus, out.DurationMs = &status, n.DurationMS
		if signer != nil {
			audio := "/v1/notes/" + n.ID.String() + "/audio?t=" + url.QueryEscape(signer.Token(userID, n.NodeID, n.ID))
			out.AudioUrl = &audio
		}
	}
	return out
}

// NoteAudio serves GET /v1/notes/{id}/audio (Range, If-Modified-Since) with the note's media type.
// The caller comes from CallerForContent(r, note.NodeID): a bearer principal, or a t token issued
// for that node with the note id in the version slot. Without a bearer principal, a token whose
// slot holds anything but this note's id (another note, a file version, uuid.Nil) is NotFound.
// Errors go out through WriteError.
func NoteAudio(svc *notes.Service, signer *auth.ContentSigner) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		notFound := apperr.New(apperr.NotFound, "note_not_found", "no such note")
		id, err := uuid.Parse(r.PathValue("id"))
		if err != nil {
			WriteError(w, r, notFound)
			return
		}
		n, found, err := svc.Get(ctx, id)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		if !found {
			WriteError(w, r, notFound)
			return
		}
		p, slot, err := signer.CallerForContent(r, n.NodeID)
		if err != nil {
			WriteError(w, r, err)
			return
		}
		if _, bearer := auth.From(ctx); !bearer && slot != n.ID {
			WriteError(w, r, notFound) // a token for another note, a file version or nothing
			return
		}
		rc, mimeType, modTime, err := svc.Audio(ctx, p, id) // checks the access to the file
		if err != nil {
			WriteError(w, r, err)
			return
		}
		defer func() { _ = rc.Close() }()
		h := w.Header()
		h.Set("Content-Type", mimeType)
		h.Set("Cache-Control", "private, max-age=0")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", "sandbox")
		http.ServeContent(w, r, "", modTime, rc)
	})
}
