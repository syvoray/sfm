// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package importer brings an existing collection on the server's disk into a user's personal
// space: read-only, resumable, and at backfill priority so that uploads keep going first.
package importer

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/blob"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// JobKind is the kind of the job that walks an import.
const JobKind = "import"

// Import states.
const (
	stateQueued  = "queued"
	stateRunning = "running"
	stateDone    = "done"
	stateFailed  = "failed"
)

// Request describes an import.
type Request struct {
	SourceDir string // a directory the workers see at the same path
	UserEmail string // matched without regard to case
	Into      string // folder path in the user's personal space; "" or "/" is its root; missing folders are created
}

// Status is where an import stands.
type Status struct {
	ID        uuid.UUID
	State     string // queued | running | done | failed
	SourceDir string // absolute
	DestPath  string // "/Imported/2024"
	// Counters of the latest attempt: a resumed import counts as skipped what an earlier attempt brought in.
	Imported, Skipped, Ignored, Failed int64
	Bytes                              int64 // bytes imported by the latest attempt
	LastError                          string
}

// Importer starts imports and walks them in the worker.
type Importer struct {
	st    *store.Store
	fs    *files.Service
	blobs blob.Store
	q     *jobs.Queue
	log   *slog.Logger
}

// New returns an importer; q receives the import jobs.
func New(st *store.Store, fs *files.Service, blobs blob.Store, q *jobs.Queue, log *slog.Logger) *Importer {
	return &Importer{st: st, fs: fs, blobs: blobs, q: q, log: log}
}

// payload is the payload of an import job.
type payload struct {
	ImportID uuid.UUID `json:"import_id"`
}

const (
	importTimeout  = 24 * time.Hour
	importAttempts = 3
	recordTimeout  = 10 * time.Second
)

// Start validates req, resolves (creating) the destination folder, records the import and
// enqueues its job at jobs.PriorityBackfill, all before returning. Errors: apperr.Invalid with
// code source_not_found, source_not_directory, user_not_found or invalid_destination;
// apperr.Conflict import_in_progress when the same directory is already being imported into the
// same folder.
func (im *Importer) Start(ctx context.Context, req Request) (uuid.UUID, error) {
	source, err := checkSource(req.SourceDir)
	if err != nil {
		return uuid.Nil, err
	}
	q := im.st.Queries()
	email := strings.TrimSpace(req.UserEmail)
	userID, err := q.ImportUserIDByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, apperr.New(apperr.Invalid, "user_not_found", "no user with e-mail "+email)
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("importer: find the user: %w", err)
	}
	dest, destPath, err := im.destination(ctx, userID, req.Into)
	if err != nil {
		return uuid.Nil, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.Nil, fmt.Errorf("importer: id: %w", err)
	}
	err = im.st.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		if err := q.InsertImport(ctx, db.InsertImportParams{
			ID: id, UserID: userID, DestID: dest, DestPath: destPath, SourceDir: source,
		}); err != nil {
			return err
		}
		_, err := im.q.EnqueueTx(ctx, tx, jobs.EnqueueParams{
			Kind: JobKind, Payload: payload{ImportID: id}, Priority: jobs.PriorityBackfill, UniqueKey: id.String(),
		})
		return err
	})
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "imports_active_idx" {
		return uuid.Nil, apperr.New(apperr.Conflict, "import_in_progress", source+" is already being imported into "+destPath)
	}
	if err != nil {
		return uuid.Nil, fmt.Errorf("importer: record the import: %w", err)
	}
	return id, nil
}

// checkSource resolves dir to an absolute path and checks that it is a directory here, with the
// errors Start and Survey give.
func checkSource(dir string) (string, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return "", apperr.New(apperr.Invalid, "source_not_found", "source directory "+dir+" does not exist")
	}
	abs = filepath.Clean(abs)
	info, err := os.Stat(abs)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", apperr.New(apperr.Invalid, "source_not_found", "source directory "+abs+" does not exist")
	case err != nil:
		return "", apperr.New(apperr.Invalid, "source_not_found", "source directory "+abs+" cannot be read")
	case !info.IsDir():
		return "", apperr.New(apperr.Invalid, "source_not_directory", abs+" is not a directory")
	}
	return abs, nil
}

// destination resolves Into in the user's personal space, creating the missing folders.
func (im *Importer) destination(ctx context.Context, userID uuid.UUID, into string) (uuid.UUID, string, error) {
	invalid := apperr.New(apperr.Invalid, "invalid_destination", "invalid destination folder "+into)
	var segments []string
	for _, s := range strings.Split(into, "/") {
		switch s {
		case "":
			continue
		case ".", "..":
			return uuid.Nil, "", invalid
		}
		segments = append(segments, s)
	}
	space, err := im.fs.PersonalSpace(ctx, userID)
	if err != nil {
		return uuid.Nil, "", err
	}
	folder, err := im.fs.SpaceRoot(ctx, space)
	if err != nil {
		return uuid.Nil, "", err
	}
	names := make([]string, 0, len(segments))
	for _, s := range segments {
		folder, err = im.fs.EnsureFolder(ctx, folder.ID, s, userID)
		if refused(err) {
			return uuid.Nil, "", invalid // a name SFM refuses, or a file in the way
		}
		if err != nil {
			return uuid.Nil, "", err
		}
		names = append(names, folder.Name)
	}
	return folder.ID, "/" + strings.Join(names, "/"), nil
}

// Status returns where an import stands; apperr.NotFound import_not_found for an unknown id.
func (im *Importer) Status(ctx context.Context, id uuid.UUID) (Status, error) {
	row, err := im.st.Queries().GetImport(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Status{}, apperr.New(apperr.NotFound, "import_not_found", "no such import")
	}
	if err != nil {
		return Status{}, fmt.Errorf("importer: get import: %w", err)
	}
	return Status{
		ID: row.ID, State: row.State, SourceDir: row.SourceDir, DestPath: row.DestPath,
		Imported: row.FilesImported, Skipped: row.FilesSkipped, Ignored: row.FilesIgnored, Failed: row.FilesFailed,
		Bytes: row.BytesImported, LastError: row.LastError,
	}, nil
}

// Register makes q run import jobs one at a time per process, 24 hours per attempt, 3 attempts;
// an import job that fails for good marks the import failed.
func (im *Importer) Register(q *jobs.Queue) {
	q.Register(JobKind, im.Handle, jobs.KindOptions{Concurrency: 1, Timeout: importTimeout, MaxAttempts: importAttempts})
	q.OnFailed(JobKind, func(ctx context.Context, job jobs.Job, cause error) {
		var p payload
		if err := json.Unmarshal(job.Payload, &p); err != nil {
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
		defer cancel()
		if err := im.st.Queries().SetImportState(ctx, db.SetImportStateParams{
			ID: p.ImportID, State: stateFailed, LastError: cleanText(cause.Error()),
		}); err != nil {
			im.log.Warn("marking an import failed did not work", slog.String("import_id", p.ImportID.String()),
				slog.String("error", err.Error()))
		}
	})
}

// refused reports an error SFM gives for the data itself (a name it refuses, a file in the
// way): retrying cannot help.
func refused(err error) bool {
	var ae *apperr.Error
	return errors.As(err, &ae) && (ae.Kind == apperr.Invalid || ae.Kind == apperr.Conflict)
}

func isNotFound(err error) bool {
	var ae *apperr.Error
	return errors.As(err, &ae) && ae.Kind == apperr.NotFound
}
