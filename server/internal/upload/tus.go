// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package upload

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/tus/tusd/v2/pkg/handler"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// secretBytes is the length of the random upload id, before base64url (43 characters).
const secretBytes = 32

// Register mounts the tus routes on mux: POST and OPTIONS /v1/uploads, and
// HEAD, PATCH and DELETE /v1/uploads/{upload_id}.
func (s *Service) Register(mux *http.ServeMux, problem Problem) {
	s.problem = problem
	mw := s.tus.Middleware
	// The Location fix wraps outside the middleware: tusd keeps the ResponseWriter it got there.
	mux.Handle("POST /v1/uploads", relativeLocation(mw(http.HandlerFunc(s.tus.PostFile))))
	mux.Handle("OPTIONS /v1/uploads", mw(http.NotFoundHandler()))
	// tusd takes the upload id from the whole remaining path.
	strip := func(f http.HandlerFunc) http.Handler { return http.StripPrefix("/v1/uploads/", mw(f)) }
	mux.HandleFunc("HEAD /v1/uploads/{upload_id}", s.head(strip(s.tus.HeadFile)))
	mux.HandleFunc("PATCH /v1/uploads/{upload_id}", s.patch(strip(s.tus.PatchFile)))
	mux.HandleFunc("DELETE /v1/uploads/{upload_id}", s.del(strip(s.tus.DelFile)))
}

// beforeCreate checks the caller and the metadata, and records the upload under a new secret.
func (s *Service) beforeCreate(ev handler.HookEvent) (handler.HTTPResponse, handler.FileInfoChanges, error) {
	ctx := ev.Context
	secret, name, err := s.create(ctx, ev.Upload.MetaData)
	if err != nil {
		return handler.HTTPResponse{}, handler.FileInfoChanges{}, s.tusError(ctx, err)
	}
	// The client's metadata stays out of the data directory.
	return handler.HTTPResponse{}, handler.FileInfoChanges{ID: secret, MetaData: handler.MetaData{"name": name}}, nil
}

func (s *Service) create(ctx context.Context, meta handler.MetaData) (secret, name string, err error) {
	p, err := auth.Require(ctx)
	if err != nil {
		return "", "", err
	}
	name = meta["name"]
	if name == "" {
		name = meta["filename"]
	}
	if name, err = files.CleanName(name); err != nil {
		return "", "", err
	}
	onConflict := meta["on_conflict"]
	if onConflict == "" {
		onConflict = files.OnConflictVersion
	}
	if onConflict != files.OnConflictVersion && onConflict != files.OnConflictRename && onConflict != files.OnConflictFail {
		return "", "", invalid("invalid_on_conflict", "on_conflict must be version, rename or fail")
	}
	var mtime *time.Time
	if v := meta["client_mtime"]; v != "" {
		t, err := time.Parse(time.RFC3339, v)
		if err != nil {
			return "", "", invalid("invalid_client_mtime", "client_mtime must be an RFC 3339 time")
		}
		mtime = &t
	}
	contentType := meta["content_type"]
	if contentType == "" {
		contentType = meta["filetype"]
	}
	if _, _, err := mime.ParseMediaType(contentType); err != nil {
		contentType = "" // unreadable: the file service works the type out
	}
	parent, err := s.target(ctx, p, meta["parent_id"], meta["space_id"])
	if err != nil {
		return "", "", err
	}
	device := ""
	if p.SessionID != uuid.Nil {
		if sess, err := s.accounts.Session(ctx, p.SessionID); err == nil {
			device = sess.DeviceName
		}
	}
	raw := make([]byte, secretBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", "", fmt.Errorf("upload: secret: %w", err)
	}
	secret = base64.RawURLEncoding.EncodeToString(raw)
	id, err := uuid.NewV7()
	if err != nil {
		return "", "", fmt.Errorf("upload: id: %w", err)
	}
	if err := s.st.Queries().CreateUpload(ctx, db.CreateUploadParams{
		ID: id, TokenHash: tokenHash(secret), UserID: p.UserID, ParentID: parent, Name: name, Mime: contentType,
		ClientMtime: mtime, OnConflict: onConflict, Device: device, ExpiresAt: s.Now().Add(s.cfg.TTL),
	}); err != nil {
		return "", "", fmt.Errorf("upload: record upload: %w", err)
	}
	return secret, name, nil
}

// target is the folder the upload goes to: parent_id, else the root of space_id, else the root
// of the personal space. The principal must be able to write there.
func (s *Service) target(ctx context.Context, p auth.Principal, parentID, spaceID string) (uuid.UUID, error) {
	switch {
	case parentID != "":
		id, err := uuid.Parse(parentID)
		if err != nil {
			return uuid.Nil, invalid("invalid_parent_id", "parent_id must be a folder id")
		}
		n, err := s.files.Authorize(ctx, p, id, files.AccessWrite)
		if err != nil {
			return uuid.Nil, err
		}
		if n.TrashedAt != nil {
			return uuid.Nil, apperr.New(apperr.NotFound, "node_not_found", "no such file or folder")
		}
		if n.Kind != files.KindFolder {
			return uuid.Nil, invalid("not_a_folder", "the parent must be a folder")
		}
		return id, nil
	case spaceID != "":
		id, err := uuid.Parse(spaceID)
		if err != nil {
			return uuid.Nil, invalid("invalid_space_id", "space_id must be a space id")
		}
		root, err := s.files.SpaceRoot(ctx, id)
		if err != nil {
			return uuid.Nil, err
		}
		if _, err := s.files.Authorize(ctx, p, root.ID, files.AccessWrite); err != nil {
			var ae *apperr.Error
			if errors.As(err, &ae) && ae.Kind == apperr.NotFound {
				return uuid.Nil, apperr.New(apperr.NotFound, "space_not_found", "no such space")
			}
			return uuid.Nil, err
		}
		return root.ID, nil
	default:
		space, err := s.files.PersonalSpace(ctx, p.UserID)
		if err != nil {
			return uuid.Nil, err
		}
		root, err := s.files.SpaceRoot(ctx, space)
		if err != nil {
			return uuid.Nil, err
		}
		return root.ID, nil
	}
}

// beforeFinishResponse turns the upload into a file before tusd answers the request that
// completed it, and adds the file to the answer.
func (s *Service) beforeFinishResponse(ev handler.HookEvent) (handler.HTTPResponse, error) {
	res, err := s.Finish(ev.Context, ev.Upload.ID)
	if err != nil {
		return handler.HTTPResponse{}, s.tusError(ev.Context, err)
	}
	h := handler.HTTPHeader{}
	setFinished(func(k, v string) { h[k] = v }, res)
	return handler.HTTPResponse{Header: h}, nil
}

// tusError makes err the response tusd sends, rendered by the API's Problem.
func (s *Service) tusError(ctx context.Context, err error) error {
	status, header, body := s.problem(ctx, err)
	h := handler.HTTPHeader{}
	for k := range header {
		h[k] = header.Get(k)
	}
	return handler.Error{
		ErrorCode:    "ERR_SFM",
		Message:      http.StatusText(status),
		HTTPResponse: handler.HTTPResponse{StatusCode: status, Body: string(body), Header: h},
	}
}

// head answers a finished upload itself. Otherwise tusd answers; when that says the upload is
// complete (a finish that failed earlier), it finishes it now.
func (s *Service) head(next http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		secret := r.PathValue("upload_id")
		row, ok := s.lookup(w, r, secret)
		if !ok {
			return
		}
		if row.CompletedAt != nil {
			writeFinished(w, http.StatusOK, resultOf(row))
			return
		}
		rec := &headerRecorder{header: http.Header{}}
		next.ServeHTTP(rec, r)
		offset, length := rec.header.Get("Upload-Offset"), rec.header.Get("Upload-Length")
		if rec.status == http.StatusOK && offset != "" && offset == length {
			res, err := s.Finish(r.Context(), secret)
			if err != nil {
				s.writeProblem(w, r, err)
				return
			}
			writeFinished(w, http.StatusOK, res)
			return
		}
		for k, v := range rec.header {
			w.Header()[k] = v
		}
		w.WriteHeader(rec.status)
	}
}

// patch answers a finished upload itself: 204 at its final offset, upload_finished elsewhere.
// Otherwise tusd answers, through a writer that finishes the upload when tusd returns its early
// 204 for a repeated final PATCH (which does not run the finish hook).
func (s *Service) patch(next http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		secret := r.PathValue("upload_id")
		row, ok := s.lookup(w, r, secret)
		if !ok {
			return
		}
		if row.CompletedAt != nil {
			if r.Header.Get("Upload-Offset") == strconv.FormatInt(*row.Size, 10) {
				writeFinished(w, http.StatusNoContent, resultOf(row))
			} else {
				s.writeProblem(w, r, uploadFinished())
			}
			return
		}
		next.ServeHTTP(&finishWriter{ResponseWriter: w, s: s, r: r, secret: secret}, r)
	}
}

// del lets tusd remove an unfinished upload, then deletes its record.
func (s *Service) del(next http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		secret := r.PathValue("upload_id")
		row, ok := s.lookup(w, r, secret)
		if !ok {
			return
		}
		if row.CompletedAt != nil {
			s.writeProblem(w, r, uploadFinished())
			return
		}
		rec := &statusWriter{ResponseWriter: w}
		next.ServeHTTP(rec, r)
		if rec.status != http.StatusNoContent {
			return
		}
		// A finish that won the race keeps its record: the file exists.
		if cur, err := s.st.Queries().GetUploadByToken(r.Context(), row.TokenHash); err == nil && cur.CompletedAt == nil {
			if err := s.st.Queries().DeleteUpload(r.Context(), row.ID); err != nil {
				s.log.WarnContext(r.Context(), "upload record not deleted", "error", err.Error())
			}
		}
	}
}

// lookup finds the record of the secret in the path, or answers upload_not_found.
func (s *Service) lookup(w http.ResponseWriter, r *http.Request, secret string) (db.Upload, bool) {
	row, err := s.st.Queries().GetUploadByToken(r.Context(), tokenHash(secret))
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			err = uploadNotFound()
		} else {
			err = fmt.Errorf("upload: find upload: %w", err)
		}
		s.writeProblem(w, r, err)
		return db.Upload{}, false
	}
	return row, true
}

func (s *Service) writeProblem(w http.ResponseWriter, r *http.Request, err error) {
	status, header, body := s.problem(r.Context(), err)
	for k, v := range header {
		w.Header()[k] = v
	}
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

// writeFinished answers for an upload that became a file.
func writeFinished(w http.ResponseWriter, status int, res Result) {
	h := w.Header()
	h.Set("Tus-Resumable", "1.0.0")
	h.Set("Cache-Control", "no-store")
	size := strconv.FormatInt(res.Size, 10)
	h.Set("Upload-Offset", size)
	h.Set("Upload-Length", size)
	setFinished(h.Set, res)
	w.WriteHeader(status)
}

func setFinished(set func(k, v string), res Result) {
	set("Sfm-File-Id", res.NodeID.String())
	set("Sfm-Version-Id", res.VersionID.String())
}

func invalid(code, detail string) error { return apperr.New(apperr.Invalid, code, detail) }

// finishWriter watches tusd's PATCH answer. A 204 without the file headers is either an ordinary
// chunk or the early answer to a repeated final PATCH: Finish tells which.
type finishWriter struct {
	http.ResponseWriter
	s        *Service
	r        *http.Request
	secret   string
	checked  bool
	replaced bool // the answer became a problem; tusd's own writes are dropped
}

func (fw *finishWriter) WriteHeader(code int) {
	if !fw.checked {
		fw.checked = true
		if code == http.StatusNoContent && fw.Header().Get("Sfm-File-Id") == "" {
			res, err := fw.s.Finish(fw.r.Context(), fw.secret)
			var ae *apperr.Error
			switch {
			case err == nil:
				setFinished(fw.Header().Set, res)
			case errors.As(err, &ae) && ae.Code == "upload_incomplete":
				// an ordinary chunk
			default:
				fw.replaced = true
				fw.s.writeProblem(fw.ResponseWriter, fw.r, err)
				return
			}
		}
	}
	if fw.replaced {
		return
	}
	fw.ResponseWriter.WriteHeader(code)
}

func (fw *finishWriter) Write(b []byte) (int, error) {
	if !fw.checked {
		fw.WriteHeader(http.StatusOK)
	}
	if fw.replaced {
		return len(b), nil
	}
	return fw.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the connection (tusd extends read deadlines).
func (fw *finishWriter) Unwrap() http.ResponseWriter { return fw.ResponseWriter }

// headerRecorder keeps only the status and headers of an answer.
type headerRecorder struct {
	header http.Header
	status int
}

func (h *headerRecorder) Header() http.Header { return h.header }

func (h *headerRecorder) Write(b []byte) (int, error) {
	if h.status == 0 {
		h.status = http.StatusOK
	}
	return len(b), nil
}

func (h *headerRecorder) WriteHeader(code int) {
	if h.status == 0 {
		h.status = code
	}
}

// statusWriter records the status it passes through.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (s *statusWriter) WriteHeader(code int) {
	if s.status == 0 {
		s.status = code
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }

// relativeLocation turns tusd's absolute Location (http://host/v1/uploads/<id>) into a path.
func relativeLocation(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(&locationWriter{ResponseWriter: w}, r)
	})
}

type locationWriter struct {
	http.ResponseWriter
	fixed bool
}

func (lw *locationWriter) fix() {
	if lw.fixed {
		return
	}
	lw.fixed = true
	if loc := lw.Header().Get("Location"); loc != "" {
		if u, err := url.Parse(loc); err == nil && u.Path != "" {
			lw.Header().Set("Location", u.EscapedPath())
		}
	}
}

func (lw *locationWriter) WriteHeader(code int) {
	lw.fix()
	lw.ResponseWriter.WriteHeader(code)
}

func (lw *locationWriter) Write(b []byte) (int, error) {
	lw.fix()
	return lw.ResponseWriter.Write(b)
}

func (lw *locationWriter) Unwrap() http.ResponseWriter { return lw.ResponseWriter }
