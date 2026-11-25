// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// ReanalyzeFilter picks the files of POST /v1/admin/reanalyze; a nil field matches every live file.
type ReanalyzeFilter struct {
	SpaceID  *uuid.UUID
	Category *string // the category of the current version (files.SetCategory); any key, also one the taxonomy no longer has
}

// ReanalyzeEstimate is what analysing those files again costs: one analyze call per file, each
// estimated as EstimatePending estimates a pending analyze (PendingAnalyzeTokens input tokens).
type ReanalyzeEstimate struct {
	Files       int64
	Calls       int64
	InputTokens int64
	External    bool // AI.Status(ai.RoleChat).Locality == "external"
}

// ReanalyzeFiles counts the live files (not trashed, with a current version) that match f. Unless
// dryRun, it then does for the current version of each one what Reanalyze(all=false) does for a
// single file (analyze stage pending; analyze enqueued now, VersionJob payload, the version id as
// UniqueKey), but at jobs.PriorityBackfill: asking again before those jobs ran moves them instead
// of adding more, and uploads go first. queued counts the files enqueued (0 with dryRun). Without
// a chat model it still answers and enqueues; the jobs park as nomodel:chat when they run.
//
// A version without a run yet (stored before the probe existed and not backfilled) is skipped: it
// gets its whole plan, analysis included, when the backfill probes it.
func (in *Ingest) ReanalyzeFiles(ctx context.Context, f ReanalyzeFilter, dryRun bool) (est ReanalyzeEstimate, queued int64, err error) {
	rows, err := in.d.Store.Queries().ListReanalysisTargets(ctx, db.ListReanalysisTargetsParams{SpaceID: f.SpaceID, Category: f.Category})
	if err != nil {
		return ReanalyzeEstimate{}, 0, fmt.Errorf("pipeline: reanalysis targets: %w", err)
	}
	pending := make([]PendingJob, len(rows))
	for i := range rows {
		pending[i] = PendingJob{Kind: StageAnalyze}
	}
	calls, units := EstimatePending(ai.RoleChat, pending, in.d.Config)
	est = ReanalyzeEstimate{
		Files: int64(len(rows)), Calls: calls, InputTokens: int64(units),
		External: in.d.AI.Status(ai.RoleChat).Locality == "external",
	}
	if dryRun {
		return est, 0, nil
	}
	// Each file in one transaction, the stage with its job, detached from the request (a client
	// that goes away stops nothing halfway), and without one pipeline.progress event per file.
	ctx = context.WithoutCancel(ctx)
	state, reason := in.roleState(ai.RoleChat)
	now := in.d.Now()
	for _, r := range rows {
		err := in.d.Store.InTx(ctx, func(tx pgx.Tx, _ *db.Queries) error {
			if err := in.d.Runs.setStageTx(ctx, tx, r.VersionID, StageAnalyze, state, reason); err != nil {
				return err
			}
			return in.enqueue(ctx, tx, StageAnalyze, VersionJob{NodeID: r.NodeID, VersionID: r.VersionID}, jobs.PriorityBackfill, now)
		})
		if errors.Is(err, ErrNoRun) {
			continue
		}
		if err != nil {
			return est, queued, err
		}
		queued++
	}
	return est, queued, nil
}
