// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package cli

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"time"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/analysis"
	"github.com/syvoray/sfm/server/internal/extract"
	"github.com/syvoray/sfm/server/internal/importer"
	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/notes"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/thumbs"
	"github.com/syvoray/sfm/server/internal/toolrun"
)

// background is what every process that feeds or runs the job queue builds the same way.
type background struct {
	queue    *jobs.Queue
	runs     *pipeline.Runs
	arts     *pipeline.Artifacts
	thumbs   *thumbs.Store
	prober   *pipeline.Prober
	importer *importer.Importer

	// P05: the ingestion.
	tools    toolrun.Options // the limits of the external programs (SFM_TOOL_TIMEOUT, SFM_TOOL_MEMORY_MB)
	analyses *analysis.Store
	notes    *notes.Service
	chunks   *pipeline.Chunks
	ingest   *pipeline.Ingest
}

// Intervals of the periodic tasks work schedules.
const (
	purgeTrashEvery       = time.Hour
	pruneVersionsEvery    = time.Hour
	uploadsCleanupEvery   = time.Hour
	thumbsSweepEvery      = 24 * time.Hour
	pipelineBackfillEvery = 24 * time.Hour // new versions get their run from the hook; this is for older files
)

// newBackground builds, over the services of a, the queue (no Run), the pipeline (publishing
// through a.hub), the thumbnail store at <DataDir>/thumbs and the importer, installs on a.files
// the new-version hook and the pipeline lookup, and attaches the queue to the AI service.
func newBackground(a *app, log *slog.Logger) *background {
	queue := jobs.New(a.store, a.cfg.DatabaseURL, jobs.Options{Logger: log})
	runs := pipeline.NewRuns(a.store, a.files, a.hub, log)
	arts := pipeline.NewArtifacts(a.store)
	memoryMB := a.cfg.ToolMemoryMB
	if memoryMB == 0 {
		memoryMB = -1 // SFM_TOOL_MEMORY_MB=0 disables the limit
	}
	tools := toolrun.Options{Timeout: a.cfg.ToolTimeout, MemoryMB: memoryMB}
	th := thumbs.NewStore(filepath.Join(a.cfg.DataDir, "thumbs"), tools)
	b := &background{
		queue: queue, runs: runs, arts: arts, thumbs: th, tools: tools,
		prober: pipeline.NewProber(pipeline.ProberDeps{
			Store: a.store, Files: a.files, Blobs: a.blobs, Runs: runs, Artifacts: arts, Thumbs: th, Tools: tools, Logger: log,
		}),
		importer: importer.New(a.store, a.files, a.blobs, queue, log),
	}
	a.files.OnVersionCreated(runs.NewVersionHook(queue))
	a.files.SetPipelineLookup(runs.Lookup)
	// Status changes of this process release the parked jobs; the health checker runs where the
	// queue runs (its advisory lock keeps one at a time).
	a.ai.AttachQueue(queue)
	b.ingestion(a, log)
	return b
}

// ingestion builds the P05 services: notes, analyses, chunks and the stages, with their hooks on
// the runs and the notes, and the pending work the AI layer estimates before a role is bound.
func (b *background) ingestion(a *app, log *slog.Logger) {
	tika, err := extract.NewTika(a.cfg.TikaURL, extract.TikaTimeout)
	if err != nil {
		panic(fmt.Sprintf("SFM_TIKA_URL passed config.Load but not extract.NewTika: %v", err)) // a programming error
	}
	tools := extract.Tools{Base: b.tools}
	b.analyses = analysis.NewStore(a.store)
	b.chunks = pipeline.NewChunks(a.store)
	b.notes = notes.New(notes.Deps{
		Store: a.store, Files: a.files, Blobs: a.blobs, Publish: a.hub.Publish,
		ASRBound:    func() bool { return a.ai.Status(ai.RoleASR).Bound },
		Probe:       tools.ProbeMedia,
		MaxDuration: a.cfg.NoteMaxDuration,
	})
	b.ingest = pipeline.NewIngest(pipeline.IngestDeps{
		Store: a.store, Files: a.files, Blobs: a.blobs, Jobs: b.queue, Runs: b.runs, Artifacts: b.arts,
		Chunks: b.chunks, Analyses: b.analyses, Notes: b.notes, Tika: tika, Tools: tools, AI: a.ai, Logger: log,
		Config: pipeline.IngestConfig{
			VisionMaxPDFPages: a.cfg.VisionMaxPDFPages, MediaMaxAnalyzed: a.cfg.MediaMaxAnalyzed, NoteMaxDuration: a.cfg.NoteMaxDuration,
		},
	})
	b.ingest.Hooks()

	// The index (P06), over the readers of P02 and P05: its pending work adds the embeddings.
	parts, err := newIndexParts(a.cfg, log, a.store, index.SourceDeps{
		Files: a.files, Analyses: b.analyses, Notes: b.notes, Runs: b.runs, Artifacts: b.arts, Chunks: b.chunks,
		Queries: a.store.Queries(),
	}, a.ai, a.hub)
	if err != nil {
		panic(fmt.Sprintf("the Qdrant settings passed config.Load but not index.Dial: %v", err)) // a programming error
	}
	parts.taxonomy = b.analyses
	a.index = parts
	a.ai.SetPendingWork(pendingWithEmbeds(b.ingest.PendingWork, parts.manager.Status))
}

// work registers, for a process that runs the queue, the probe and import handlers and the
// periodic tasks: purge-trash (1h), prune-versions (1h), uploads-cleanup (1h, a.uploads.Cleanup,
// which P02 part A ran on a ticker in app.run), thumbs-sweep (24h) and pipeline-backfill (24h;
// every task's first check is due, so it also runs right after a fresh start).
func (b *background) work(a *app) {
	if a.cfg.ToolMemoryMB > 0 && !toolrun.MemoryLimitSupported() {
		a.log.Warn("prlimit is not installed: SFM_TOOL_MEMORY_MB is not enforced on ffmpeg and poppler")
	}
	b.prober.Register(b.queue, a.cfg.ProbeConcurrency)
	b.ingest.Register(b.queue)
	b.importer.Register(b.queue)
	b.queue.Every("purge-trash", purgeTrashEvery, purgeTrash(a.files, a.cfg.TrashRetention, time.Now))
	b.queue.Every("prune-versions", pruneVersionsEvery, pruneVersions(a.files, a.cfg.VersionKeep))
	b.queue.Every("uploads-cleanup", uploadsCleanupEvery, func(ctx context.Context) error {
		n, err := a.uploads.Cleanup(ctx)
		if n > 0 {
			a.log.Info("uploads cleaned up", slog.Int("removed", n))
		}
		return err
	})
	b.queue.Every("thumbs-sweep", thumbsSweepEvery, func(ctx context.Context) error {
		n, err := b.thumbs.Sweep(ctx, func(ctx context.Context, sha256 string) (bool, error) {
			_, found, err := a.blobs.Stat(ctx, sha256)
			return found, err
		})
		if n > 0 {
			a.log.Info("thumbnails of deleted content removed", slog.Int("blobs", n))
		}
		return err
	})
	b.queue.Every("pipeline-backfill", pipelineBackfillEvery, func(ctx context.Context) error {
		for {
			n, err := b.runs.Backfill(ctx, b.queue, housekeepingBatch)
			if err != nil || n < housekeepingBatch {
				return err
			}
		}
	})
}

// purger is the part of files.Service the housekeeping tasks use.
type purger interface {
	PurgeExpired(ctx context.Context, cutoff time.Time, limit int) (int, error)
	PruneVersions(ctx context.Context, keep, limit int) (int, error)
}

// housekeepingBatch is how many items one call of a housekeeping task handles at most.
const housekeepingBatch = 500

// purgeTrash and pruneVersions call the files service in batches of housekeepingBatch until a
// batch comes back short.
func purgeTrash(p purger, retention time.Duration, now func() time.Time) func(context.Context) error {
	return func(ctx context.Context) error {
		cutoff := now().Add(-retention)
		for {
			n, err := p.PurgeExpired(ctx, cutoff, housekeepingBatch)
			if err != nil || n < housekeepingBatch {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
		}
	}
}

func pruneVersions(p purger, keep int) func(context.Context) error {
	return func(ctx context.Context) error {
		for {
			n, err := p.PruneVersions(ctx, keep, housekeepingBatch)
			if err != nil || n < housekeepingBatch {
				return err
			}
			if err := ctx.Err(); err != nil {
				return err
			}
		}
	}
}
