// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package importer

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// flushEvery is how often the counters of a running import reach the database.
const flushEvery = 2 * time.Second

// maxLastError bounds imports.last_error.
const maxLastError = 1000

// Operating-system leftovers: counted as ignored, never read.
var (
	junkFiles = map[string]bool{".DS_Store": true, "Thumbs.db": true, "desktop.ini": true}
	junkDirs  = map[string]bool{".Trashes": true, ".Spotlight-V100": true, ".fseventsd": true, ".TemporaryItems": true,
		"$RECYCLE.BIN": true, "System Volume Information": true, "@eaDir": true}
)

// decision is what an import does with one entry of the source tree.
type decision int

const (
	follow   decision = iota // a directory to walk into, or a file to bring in
	ignore                   // a file never read: an operating-system leftover, a link, a special file
	skipTree                 // a directory skipped whole, counted once as ignored
)

// rule decides from its name and type alone what an import does with an entry. Handle and
// Survey both walk by it, so that their counts never diverge.
func rule(d fs.DirEntry) decision {
	name := d.Name()
	if d.IsDir() {
		if junkDirs[name] || strings.HasPrefix(name, "._") {
			return skipTree
		}
		return follow
	}
	// Symbolic links and special files are never followed nor read.
	if d.Type()&fs.ModeType != 0 || junkFiles[name] || strings.HasPrefix(name, "._") {
		return ignore
	}
	return follow
}

// Entry states.
const (
	entryPending = "pending"
	entryDone    = "done"
)

// Handle is the jobs.Handler of JobKind; the payload is {"import_id": "<uuid>"}.
func (im *Importer) Handle(ctx context.Context, job jobs.Job) error {
	var p payload
	if err := json.Unmarshal(job.Payload, &p); err != nil {
		return fmt.Errorf("importer: payload: %w", err)
	}
	q := im.st.Queries()
	imp, err := q.GetImport(ctx, p.ImportID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // deleted with its user or its folder
	}
	if err != nil {
		return fmt.Errorf("importer: get import: %w", err)
	}
	// The walk starts at the directory itself: WalkDir does not enter a root that is a link.
	root, err := filepath.EvalSymlinks(imp.SourceDir)
	if info, statErr := os.Stat(root); err != nil || statErr != nil || !info.IsDir() {
		msg := "source directory " + imp.SourceDir + " is not visible to this worker"
		im.log.Warn("import failed", slog.String("import_id", imp.ID.String()), slog.String("error", msg))
		return q.SetImportState(ctx, db.SetImportStateParams{ID: imp.ID, State: stateFailed, LastError: cleanText(msg)})
	}
	if err := q.SetImportState(ctx, db.SetImportStateParams{ID: imp.ID, State: stateRunning}); err != nil {
		return fmt.Errorf("importer: start: %w", err)
	}
	w := &walk{im: im, imp: imp, root: root, folders: map[string]uuid.UUID{}}
	if err := w.flush(ctx); err != nil {
		return err
	}
	walkErr := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		return w.visit(ctx, p, d, err)
	})
	// The counters are recorded even when the worker is stopping.
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	if err := w.flush(rctx); err != nil && walkErr == nil {
		walkErr = err
	}
	if walkErr != nil {
		if err := ctx.Err(); err != nil {
			return err // shutdown gives the attempt back; the attempt's deadline spends it
		}
		return walkErr
	}
	if err := q.SetImportState(rctx, db.SetImportStateParams{ID: imp.ID, State: stateDone, LastError: w.lastError}); err != nil {
		return fmt.Errorf("importer: finish: %w", err)
	}
	return nil
}

// walk is one attempt of an import.
type walk struct {
	im      *Importer
	imp     db.GetImportRow
	root    string               // the source with its links resolved: where the walk runs
	folders map[string]uuid.UUID // slash path relative to the source ("." is the source) → destination folder

	imported, skipped, ignored, failed, bytes int64
	lastError                                 string
	flushed                                   time.Time
}

// source is one regular file of the source tree.
type source struct {
	path, rel, name string // absolute path, slash path relative to the source, base name
	folder          uuid.UUID
	size            int64
	mtime           time.Time // UTC, truncated to the microsecond like timestamptz
}

func (w *walk) visit(ctx context.Context, p string, d fs.DirEntry, walkErr error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	rel, err := filepath.Rel(w.root, p)
	if err != nil {
		return err
	}
	rel = filepath.ToSlash(rel)
	if walkErr != nil {
		if rel == "." {
			return walkErr // the source itself cannot be read
		}
		w.fail(rel, walkErr)
		if d != nil && d.IsDir() {
			return fs.SkipDir
		}
		return nil
	}
	if rel == "." {
		w.folders["."] = w.imp.DestID
		return nil
	}
	name := d.Name()
	switch rule(d) {
	case skipTree:
		w.ignored++
		return fs.SkipDir
	case ignore:
		w.ignored++
		return nil
	}
	if d.IsDir() {
		folder, err := w.im.fs.EnsureFolder(ctx, w.folders[path.Dir(rel)], name, w.imp.UserID)
		if refused(err) {
			w.fail(rel, err)
			return fs.SkipDir
		}
		if err != nil {
			return err
		}
		w.folders[rel] = folder.ID
		return nil
	}
	if err := w.file(ctx, p, rel, name); err != nil {
		return err
	}
	if time.Since(w.flushed) >= flushEvery {
		return w.flush(ctx)
	}
	return nil
}

// file brings one regular file in, unless an earlier run already did.
func (w *walk) file(ctx context.Context, p, rel, name string) error {
	info, err := os.Lstat(p)
	if err != nil {
		w.fail(rel, err)
		return nil
	}
	if !info.Mode().IsRegular() {
		w.ignored++ // replaced by something else since the directory was read
		return nil
	}
	if _, err := files.CleanName(name); err != nil {
		w.fail(rel, err) // a name SFM refuses (one that is not UTF-8, say), refused before anything is stored
		return nil
	}
	src := source{path: p, rel: rel, name: name, folder: w.folders[path.Dir(rel)], size: info.Size(),
		mtime: info.ModTime().UTC().Truncate(time.Microsecond)}
	q := w.im.st.Queries()
	row, err := q.GetImportEntry(ctx, db.GetImportEntryParams{DestID: w.imp.DestID, SourcePath: p})
	var entry *db.GetImportEntryRow
	switch {
	case err == nil:
		entry = &row
	case !errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("importer: entry: %w", err)
	}
	if entry != nil && entry.State == entryDone {
		if entry.Size == src.size && entry.Mtime.Equal(src.mtime) {
			w.skipped++
			return nil
		}
		sum, err := hashFile(p)
		if err != nil {
			w.fail(rel, err)
			return nil
		}
		if sum == entry.Sha256 {
			// Only the date changed: nothing to store.
			if err := w.record(ctx, src, sum, entryDone, entry.NodeID); err != nil {
				return err
			}
			w.skipped++
			return nil
		}
	}
	return w.bring(ctx, src, entry)
}

// bring stores the content and files it, then records the entry as done.
func (w *walk) bring(ctx context.Context, src source, entry *db.GetImportEntryRow) error {
	for retried := false; ; retried = true {
		sum, err := w.put(ctx, src.path)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			w.fail(src.rel, err)
			return nil
		}
		var linked *uuid.UUID
		if entry != nil {
			linked = entry.NodeID
		}
		if err := w.record(ctx, src, sum, entryPending, linked); err != nil {
			return err
		}
		nodeID, adopted, err := w.place(ctx, src, sum, entry)
		if errors.Is(err, files.ErrBlobMissing) && !retried {
			continue // a purge released the same content between Put and PutFile: store it again
		}
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if refused(err) {
				w.fail(src.rel, err)
				return nil
			}
			return err
		}
		// Recorded even when the worker is stopping: the file is in.
		if err := w.record(context.WithoutCancel(ctx), src, sum, entryDone, &nodeID); err != nil {
			return err
		}
		if adopted {
			w.skipped++
		} else {
			w.imported++
			w.bytes += src.size
		}
		return nil
	}
}

// place files the content. A source file that was imported before becomes the next version of
// the file it became, wherever the user moved or renamed it. An entry left pending by an attempt
// that stopped around its PutFile adopts the live file of that name when it holds this very
// content (that PutFile went through). Everything else is a new file under a free name ("a
// (2).txt"): a user's own file is never touched.
func (w *walk) place(ctx context.Context, src source, sum string, entry *db.GetImportEntryRow) (uuid.UUID, bool, error) {
	put := files.PutFileParams{ParentID: src.folder, Name: src.name, BlobSHA256: sum, Size: src.size,
		ClientMTime: &src.mtime, CreatedBy: w.imp.UserID, OnConflict: "rename"}
	if entry != nil && entry.NodeID != nil {
		n, err := w.im.fs.Node(ctx, *entry.NodeID)
		switch {
		case err == nil && n.TrashedAt == nil && n.ParentID != nil && n.Kind == files.KindFile:
			put.ParentID, put.Name, put.OnConflict = *n.ParentID, n.Name, "version"
		case err != nil && !isNotFound(err):
			return uuid.Nil, false, err
		}
	} else if entry != nil && entry.State == entryPending {
		id, ok, err := w.sameContent(ctx, src.folder, src.name, sum)
		if err != nil || ok {
			return id, ok, err
		}
	}
	n, _, err := w.im.fs.PutFile(ctx, put)
	return n.ID, false, err
}

// sameContent finds the live file called name in folder whose current version is sum.
func (w *walk) sameContent(ctx context.Context, folder uuid.UUID, name, sum string) (uuid.UUID, bool, error) {
	clean, err := files.CleanName(name)
	if err != nil {
		return uuid.Nil, false, nil
	}
	child, err := w.im.st.Queries().GetLiveChild(ctx, db.GetLiveChildParams{ParentID: &folder, NormalizedName: files.NameKey(clean)})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, fmt.Errorf("importer: find the file: %w", err)
	}
	if files.NodeKind(child.Kind) != files.KindFile {
		return uuid.Nil, false, nil
	}
	v, err := w.im.fs.CurrentVersion(ctx, child.ID)
	if isNotFound(err) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	return child.ID, v.BlobSHA256 == sum, nil
}

// put stores the file's content, opened read-only.
func (w *walk) put(ctx context.Context, p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	sum, _, err := w.im.blobs.Put(ctx, f)
	return sum, err
}

func (w *walk) record(ctx context.Context, src source, sum, state string, node *uuid.UUID) error {
	err := w.im.st.Queries().UpsertImportEntry(ctx, db.UpsertImportEntryParams{
		DestID: w.imp.DestID, SourcePath: src.path, Size: src.size, Mtime: src.mtime, Sha256: sum, State: state, NodeID: node,
	})
	if err != nil {
		return fmt.Errorf("importer: record %s: %w", src.rel, err)
	}
	return nil
}

// fail counts a file or directory that could not be brought in.
func (w *walk) fail(rel string, err error) {
	w.failed++
	reason := err.Error()
	var ae *apperr.Error
	var pe *fs.PathError
	switch {
	case errors.As(err, &ae):
		reason = ae.Detail
	case errors.As(err, &pe):
		reason = pe.Err.Error()
	}
	w.lastError = cleanText(rel + ": " + reason)
	w.im.log.Warn("import: a file was not brought in", slog.String("import_id", w.imp.ID.String()),
		slog.String("path", strings.ToValidUTF8(rel, "?")), slog.String("error", reason))
}

func (w *walk) flush(ctx context.Context) error {
	w.flushed = time.Now()
	err := w.im.st.Queries().SetImportCounts(ctx, db.SetImportCountsParams{
		ID: w.imp.ID, FilesImported: w.imported, FilesSkipped: w.skipped, FilesIgnored: w.ignored, FilesFailed: w.failed,
		BytesImported: w.bytes, LastError: w.lastError,
	})
	if err != nil {
		return fmt.Errorf("importer: record the counters: %w", err)
	}
	return nil
}

func hashFile(p string) (string, error) {
	f, err := os.Open(p)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// cleanText makes a message storable as text: valid UTF-8, no NUL, at most maxLastError bytes.
func cleanText(s string) string {
	s = strings.ToValidUTF8(strings.ReplaceAll(s, "\x00", ""), "?")
	if len(s) <= maxLastError {
		return s
	}
	cut := maxLastError
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut]
}
