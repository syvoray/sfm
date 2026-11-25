// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"path/filepath"
	"strings"
	"time"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/blob"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/thumbs"
	"github.com/syvoray/sfm/server/internal/toolrun"
)

// ProberDeps are what the probe stage works with.
type ProberDeps struct {
	Store     *store.Store
	Files     *files.Service
	Blobs     blob.Store
	Runs      *Runs
	Artifacts *Artifacts
	Thumbs    *thumbs.Store
	Tools     toolrun.Options
	Logger    *slog.Logger
}

// Prober runs the probe stage: what a version really is, its technical metadata and its thumbnails.
type Prober struct{ d ProberDeps }

// NewProber returns the probe stage over d.
func NewProber(d ProberDeps) *Prober { return &Prober{d: d} }

const (
	probeTimeout     = 10 * time.Minute
	probeAttempts    = 5
	failedStageWait  = 10 * time.Second
	maxStageReason   = 200
	maxThumbnailSeek = 30 * time.Second
)

// Register makes q run probe jobs (kind StageProbe) with the given concurrency, 10 minutes per
// attempt and 5 attempts, and marks the probe stage failed when a probe job fails for good.
func (p *Prober) Register(q *jobs.Queue, concurrency int) {
	q.Register(StageProbe, p.Handle, jobs.KindOptions{
		Concurrency: concurrency, Timeout: probeDeadline(p.d.Tools), MaxAttempts: probeAttempts,
	})
	q.OnFailed(StageProbe, func(ctx context.Context, job jobs.Job, cause error) {
		var pl ProbePayload
		if err := json.Unmarshal(job.Payload, &pl); err != nil {
			p.d.Logger.Warn("probe failed for good with an unreadable payload", slog.String("job_id", job.ID.String()))
			return
		}
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), failedStageWait)
		defer cancel()
		p.d.Logger.Warn("probe failed for good", slog.String("version_id", pl.VersionID.String()),
			slog.String("error", cause.Error()))
		if err := p.d.Runs.SetStage(ctx, pl.VersionID, StageProbe, Failed, publicReason(cause)); err != nil && !errors.Is(err, ErrNoRun) {
			p.d.Logger.Warn("marking the probe stage failed did not work",
				slog.String("version_id", pl.VersionID.String()), slog.String("error", err.Error()))
		}
	})
}

// Handle is the jobs.Handler of the probe stage (payload ProbePayload).
func (p *Prober) Handle(ctx context.Context, job jobs.Job) error {
	var pl ProbePayload
	if err := json.Unmarshal(job.Payload, &pl); err != nil {
		return fmt.Errorf("probe: payload: %w", err)
	}
	v, err := p.d.Files.Version(ctx, pl.VersionID)
	if isNotFound(err) {
		return nil // the version went away: nothing to do
	}
	if err != nil {
		return err
	}
	cur, err := p.d.Files.CurrentVersion(ctx, pl.NodeID)
	if isNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if cur.ID != v.ID {
		return p.d.Runs.SetStage(ctx, v.ID, StageProbe, Skipped, "superseded")
	}
	n, err := p.d.Files.Node(ctx, pl.NodeID)
	if isNotFound(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err := p.d.Runs.SetStage(ctx, v.ID, StageProbe, Running, ""); err != nil {
		return err
	}
	probe, err := p.inspect(ctx, v.BlobSHA256, n.Name)
	if err != nil {
		return err
	}
	if err := p.d.Artifacts.Put(ctx, v.ID, ArtifactProbe, probe); err != nil {
		return err
	}
	if err := p.d.Files.SetMediaKind(ctx, v.ID, probe.MediaKind); err != nil {
		return err
	}
	for _, fn := range p.d.Runs.afterProbeHooks() {
		if err := fn(ctx, n.ID, v.ID, probe); err != nil {
			return err
		}
	}
	return p.d.Runs.SetStage(ctx, v.ID, StageProbe, Done, "")
}

// inspect reads the blob in place and makes its thumbnails when they are missing.
func (p *Prober) inspect(ctx context.Context, sha, name string) (Probe, error) {
	_, found, err := p.d.Blobs.Stat(ctx, sha)
	if err != nil {
		return Probe{}, fmt.Errorf("blob %s: %w", sha, err)
	}
	if !found {
		return Probe{}, fmt.Errorf("blob %s: not found", sha)
	}
	path, cleanup, err := p.d.Blobs.LocalPath(ctx, sha)
	if err != nil {
		return Probe{}, fmt.Errorf("blob %s: %w", sha, err)
	}
	defer cleanup()
	ins, err := Inspect(ctx, path, name, p.d.Tools)
	if err != nil {
		return Probe{}, fmt.Errorf("blob %s: %w", sha, err)
	}
	if ins.ThumbSource != "" && !p.d.Thumbs.Has(sha) {
		var at time.Duration
		if d := ins.Probe.DurationMS; d != nil {
			at = min(time.Duration(*d)*time.Millisecond/10, maxThumbnailSeek)
		}
		err := p.d.Thumbs.Make(ctx, sha, thumbs.Source{
			Path: path, Kind: ins.ThumbSource, Orientation: ins.Orientation, Rotation: ins.Rotation, At: at,
		})
		if ctxErr := ctx.Err(); ctxErr != nil {
			return Probe{}, ctxErr
		}
		if err != nil {
			if ins.Probe.Extra == nil {
				ins.Probe.Extra = map[string]any{}
			}
			problems, _ := ins.Probe.Extra["probe_errors"].([]string)
			reason := strings.TrimPrefix(toolReason(err, path, name), "thumbs: ")
			ins.Probe.Extra["probe_errors"] = append(problems, "thumbnail: "+reason)
		}
	}
	return ins.Probe, nil
}

func isNotFound(err error) bool {
	var ae *apperr.Error
	return errors.As(err, &ae) && ae.Kind == apperr.NotFound
}

// toolsPerProbe is how many tool runs one probe makes at most: ffprobe or pdfinfo, then up to two
// for the thumbnails (pdftoppm and ffmpeg, or ffmpeg twice for a video).
const toolsPerProbe = 3

// probeDeadline is the time one probe attempt gets: 10 minutes, or more when the tools may take
// longer than that between them, so that a slow tool fails on its own timeout, as a recorded
// problem, and not on the job's deadline.
func probeDeadline(tools toolrun.Options) time.Duration {
	return max(probeTimeout, (toolsPerProbe+1)*tools.Timeout)
}

// publicReason is what the members of the space see when the probe fails for good: the error with
// the paths of the server's files (where its blobs live) cut down to their last element. The log
// keeps the whole error.
func publicReason(err error) string {
	msg := err.Error()
	var pe *fs.PathError
	if errors.As(err, &pe) && pe.Path != "" {
		msg = strings.ReplaceAll(msg, pe.Path, filepath.Base(pe.Path))
	}
	return cut(msg, maxStageReason)
}
