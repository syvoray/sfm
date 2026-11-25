// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package upload receives resumable uploads (tus 1.0.0) and turns each finished one into a file
// version, exactly once. The upload URL is the credential: it holds a random secret, and the
// database keeps only its hash.
package upload

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/tus/tusd/v2/pkg/filestore"
	"github.com/tus/tusd/v2/pkg/handler"
	"github.com/tus/tusd/v2/pkg/memorylocker"
	xslog "golang.org/x/exp/slog"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/blob"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// Config is where and how much the server accepts.
type Config struct {
	Dir     string        // unfinished uploads: <SFM_DATA_DIR>/uploads, on the same volume as the blobs
	MaxSize int64         // SFM_MAX_UPLOAD_BYTES
	TTL     time.Duration // SFM_UPLOAD_TTL
}

// Result is the file version a finished upload became.
type Result struct {
	NodeID    uuid.UUID
	VersionID uuid.UUID
	Size      int64
}

// Problem renders err the way the rest of the API renders errors, and logs its cause.
// ctx is the request context (or the tus hook context, which keeps its values).
type Problem func(ctx context.Context, err error) (status int, header http.Header, body []byte)

// finishTimeout bounds a finish that runs on after its request ended. Without a kept hash a
// 50 GiB upload is read once more, which takes minutes on a slow disk.
const finishTimeout = 30 * time.Minute

// Service is the tus endpoint and what finishes its uploads.
type Service struct {
	Now func() time.Time // time.Now unless a test replaces it

	cfg      Config
	st       *store.Store
	files    *files.Service
	blobs    blob.Store
	accounts *auth.Service
	log      *slog.Logger
	data     hashingStore
	tus      *handler.UnroutedHandler
	problem  Problem

	finished *prometheus.CounterVec
	bytes    prometheus.Counter

	// Finishes outlive the requests that start them (single-flight per upload) until Close.
	base     context.Context
	stop     context.CancelFunc
	flightMu sync.Mutex
	flights  map[string]*flight
	running  sync.WaitGroup
}

// flight is one finish in progress; every caller for the same upload waits on it.
type flight struct {
	done chan struct{}
	res  Result
	err  error
}

// New builds the service over a filestore in cfg.Dir, which it creates when missing.
func New(cfg Config, st *store.Store, fs *files.Service, blobs blob.Store, accounts *auth.Service, log *slog.Logger) (*Service, error) {
	if err := os.MkdirAll(cfg.Dir, 0o750); err != nil {
		return nil, fmt.Errorf("upload: %w", err)
	}
	base, stop := context.WithCancel(context.Background())
	s := &Service{
		Now: time.Now, cfg: cfg, st: st, files: fs, blobs: blobs, accounts: accounts, log: log,
		data: newHashingStore(cfg.Dir),
		finished: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "sfm_uploads_finished_total",
			Help: "Finished uploads turned into a file version (ok) or not (failed: retried on the next HEAD or PATCH).",
		}, []string{"result"}),
		bytes: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "sfm_upload_bytes_total",
			Help: "Bytes of the uploads that became file versions.",
		}),
		base: base, stop: stop, flights: map[string]*flight{},
	}
	composer := handler.NewStoreComposer()
	composer.UseCore(s.data)
	composer.UseTerminater(s.data)
	composer.UseLengthDeferrer(s.data)
	// Not filelocker: it locks with PID files, and in a container (always PID 1) a crash would
	// leave locks behind. No concatenation either.
	composer.UseLocker(memorylocker.New())
	h, err := handler.NewUnroutedHandler(handler.Config{
		StoreComposer:             composer,
		BasePath:                  "/v1/uploads/",
		MaxSize:                   cfg.MaxSize,
		DisableDownload:           true,
		Cors:                      &handler.CorsConfig{Disable: true},
		Logger:                    xslog.New(logBridge{h: log.Handler()}),
		PreUploadCreateCallback:   s.beforeCreate,
		PreFinishResponseCallback: s.beforeFinishResponse,
	})
	if err != nil {
		stop()
		return nil, fmt.Errorf("upload: tus handler: %w", err)
	}
	s.tus = h
	return s, nil
}

// Collectors are sfm_uploads_finished_total{result="ok|failed"} and sfm_upload_bytes_total.
func (s *Service) Collectors() []prometheus.Collector {
	return []prometheus.Collector{s.finished, s.bytes}
}

// Close stops the finishes still running after their requests ended, and waits for them. serve
// calls it before closing the store; an upload stopped this way stays complete and pending, and
// the client's next HEAD finishes it.
func (s *Service) Close() {
	s.stop()
	s.running.Wait()
}

// Finish turns the finished upload behind secret into a file version, once: later and concurrent
// calls return the same Result. apperr.Conflict "upload_incomplete" while bytes are missing;
// apperr.NotFound "upload_not_found" for an unknown secret.
//
// The work does not belong to the calling request: when ctx ends (a proxy timeout, a client that
// gave up, tusd asking the lock holder to let go for a retry), Finish returns ctx.Err() and the
// work goes on; the next call for the same upload waits for it instead of starting over.
func (s *Service) Finish(ctx context.Context, secret string) (Result, error) {
	s.flightMu.Lock()
	f, ok := s.flights[secret]
	if !ok {
		f = &flight{done: make(chan struct{})}
		s.flights[secret] = f
		// The caller's values (logger, request id) stay; its cancellation does not.
		work, cancel := context.WithTimeout(context.WithoutCancel(ctx), finishTimeout)
		stopOnClose := context.AfterFunc(s.base, cancel)
		s.running.Add(1)
		go func() {
			defer s.running.Done()
			defer cancel()
			defer stopOnClose()
			f.res, f.err = s.finish(work, secret)
			s.flightMu.Lock()
			delete(s.flights, secret)
			s.flightMu.Unlock()
			close(f.done)
		}()
	}
	s.flightMu.Unlock()
	select {
	case <-f.done:
		return f.res, f.err
	case <-ctx.Done():
		return Result{}, ctx.Err()
	}
}

func (s *Service) finish(ctx context.Context, secret string) (Result, error) {
	row, err := s.st.Queries().GetUploadByToken(ctx, tokenHash(secret))
	if errors.Is(err, pgx.ErrNoRows) {
		return Result{}, uploadNotFound()
	}
	if err != nil {
		return Result{}, redactErr(fmt.Errorf("upload: find upload: %w", err))
	}
	if row.CompletedAt != nil {
		return resultOf(row), nil
	}
	up, err := s.data.GetUpload(ctx, secret)
	if errors.Is(err, handler.ErrNotFound) {
		return Result{}, uploadNotFound()
	}
	if err != nil {
		return Result{}, redactErr(fmt.Errorf("upload: read upload: %w", err))
	}
	info, err := up.GetInfo(ctx)
	if err != nil {
		return Result{}, redactErr(fmt.Errorf("upload: read upload info: %w", err))
	}
	if info.SizeIsDeferred || info.Offset != info.Size {
		return Result{}, apperr.New(apperr.Conflict, "upload_incomplete", "the upload still misses bytes")
	}
	res, fresh, err := s.complete(ctx, row, secret, info)
	if err != nil {
		s.finished.WithLabelValues("failed").Inc()
		return Result{}, redactErr(err)
	}
	if fresh {
		s.finished.WithLabelValues("ok").Inc()
		s.bytes.Add(float64(res.Size))
	}
	return res, nil
}

// complete makes a complete upload a file version. The slow and pool-using parts (destination,
// hash, link) run before the transaction, which then needs nothing but its own connection:
// holding it while asking the pool for another made concurrent finishes wait for each other
// once the pool was exhausted.
func (s *Service) complete(ctx context.Context, row db.Upload, secret string, info handler.FileInfo) (Result, bool, error) {
	parent, err := s.destination(ctx, row)
	if err != nil {
		return Result{}, false, err
	}
	path := info.Storage[filestore.StorageKeyPath]
	sha, ok := s.data.completedHash(secret, info.Size)
	if !ok {
		if sha, err = hashFile(ctx, path); err != nil {
			return Result{}, false, fmt.Errorf("upload: hash data: %w", err)
		}
	}
	// The blob row goes first, committed on its own: if anything below fails, the sweep of
	// unreferenced blobs finds the content instead of it staying in the store forever.
	if err := s.files.RegisterBlob(ctx, sha, info.Size); err != nil {
		return Result{}, false, err
	}
	if err := s.link(ctx, path, sha, info.Size); err != nil {
		return Result{}, false, err
	}
	params := files.PutFileParams{
		ParentID: parent, Name: row.Name, BlobSHA256: sha, Size: info.Size, MIME: row.Mime,
		ClientMTime: row.ClientMtime, CreatedBy: row.UserID, OnConflict: row.OnConflict, Device: row.Device,
	}
	var res Result
	fresh := false
	err = s.st.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		cur, err := q.LockUploadByToken(ctx, row.TokenHash)
		if errors.Is(err, pgx.ErrNoRows) {
			return uploadNotFound() // deleted meanwhile
		}
		if err != nil {
			return fmt.Errorf("upload: lock upload: %w", err)
		}
		if cur.CompletedAt != nil {
			res = resultOf(cur)
			return nil
		}
		n, v, err := s.files.PutFileTx(ctx, tx, params)
		if errors.Is(err, files.ErrBlobMissing) {
			// A sweep deleted the content between our link and our claim: link it again.
			if err := s.link(ctx, path, sha, info.Size); err != nil {
				return err
			}
			n, v, err = s.files.PutFileTx(ctx, tx, params)
		}
		if err != nil {
			return err
		}
		size := info.Size
		if err := q.CompleteUpload(ctx, db.CompleteUploadParams{ID: cur.ID, NodeID: &n.ID, VersionID: &v.ID, Size: &size}); err != nil {
			return fmt.Errorf("upload: complete upload: %w", err)
		}
		res, fresh = Result{NodeID: n.ID, VersionID: v.ID, Size: size}, true
		return nil
	})
	if err != nil {
		return Result{}, false, err
	}
	return res, fresh, nil
}

// destination is the recorded folder while the user can still write to it and it is live;
// otherwise the root of the user's personal space, so that the bytes are never lost.
func (s *Service) destination(ctx context.Context, row db.Upload) (uuid.UUID, error) {
	n, err := s.files.Authorize(ctx, auth.Principal{UserID: row.UserID}, row.ParentID, files.AccessWrite)
	if err == nil && n.TrashedAt == nil && n.Kind == files.KindFolder {
		return row.ParentID, nil
	}
	var ae *apperr.Error
	if err != nil && !errors.As(err, &ae) {
		return uuid.Nil, err
	}
	space, err := s.files.PersonalSpace(ctx, row.UserID)
	if err != nil {
		return uuid.Nil, err
	}
	root, err := s.files.SpaceRoot(ctx, space)
	if err != nil {
		return uuid.Nil, err
	}
	return root.ID, nil
}

// link makes the upload's data file the blob sha: by hard link when the store can, by copy
// otherwise.
func (s *Service) link(ctx context.Context, path, sha string, size int64) error {
	if a, ok := s.blobs.(blob.Adopter); ok {
		return a.AdoptHashed(ctx, path, sha, size)
	}
	f, err := os.Open(path)
	if err != nil {
		return fmt.Errorf("upload: open data: %w", err)
	}
	defer func() { _ = f.Close() }()
	got, n, err := s.blobs.Put(ctx, f)
	if err != nil {
		return err
	}
	if got != sha || n != size {
		return errors.New("upload: the data changed while it was being stored")
	}
	return nil
}

// Cleanup removes the data of finished, expired and orphaned uploads, and the records of expired
// ones. removed counts records and orphaned data sets. serve runs it every hour.
func (s *Service) Cleanup(ctx context.Context) (removed int, err error) {
	entries, err := os.ReadDir(s.cfg.Dir)
	if err != nil {
		return 0, redactErr(fmt.Errorf("upload: read %s: %w", s.cfg.Dir, err))
	}
	now := s.Now()
	q := s.st.Queries()
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() {
			continue
		}
		if id, ok := strings.CutSuffix(name, hashStateSuffix); ok {
			// A kept hash whose upload is gone (a crash between the two removals).
			if _, err := os.Stat(filepath.Join(s.cfg.Dir, id+".info")); errors.Is(err, fs.ErrNotExist) {
				_ = os.Remove(filepath.Join(s.cfg.Dir, name))
			}
			continue
		}
		secret, ok := strings.CutSuffix(name, ".info")
		if !ok {
			continue
		}
		row, err := q.GetUploadByToken(ctx, tokenHash(secret))
		orphan := errors.Is(err, pgx.ErrNoRows)
		if err != nil && !orphan {
			return removed, redactErr(fmt.Errorf("upload: find upload: %w", err))
		}
		// A finished upload's data is already its blob (same inode): the name can go.
		if !orphan && row.CompletedAt == nil && !row.ExpiresAt.Before(now) {
			continue
		}
		if err := s.terminate(ctx, secret); err != nil {
			return removed, redactErr(err)
		}
		if orphan {
			removed++
		}
	}
	n, err := q.DeleteExpiredUploads(ctx, now)
	if err != nil {
		return removed, fmt.Errorf("upload: delete expired uploads: %w", err)
	}
	return removed + int(n), nil
}

// terminate deletes an upload's data files; data already gone is not an error.
func (s *Service) terminate(ctx context.Context, secret string) error {
	up, err := s.data.GetUpload(ctx, secret)
	if errors.Is(err, handler.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("upload: read upload: %w", err)
	}
	if err := s.data.AsTerminatableUpload(up).Terminate(ctx); err != nil {
		return fmt.Errorf("upload: remove upload data: %w", err)
	}
	return nil
}

// tokenHash is what the table keeps of a secret: its SHA-256 in hex.
func tokenHash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

func resultOf(row db.Upload) Result {
	return Result{NodeID: *row.NodeID, VersionID: *row.VersionID, Size: *row.Size}
}

func uploadNotFound() error {
	return apperr.New(apperr.NotFound, "upload_not_found", "no such upload, or it has expired")
}

func uploadFinished() error {
	return apperr.New(apperr.Conflict, "upload_finished", "the upload is finished and became a file")
}
