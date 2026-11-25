// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// probeKind is the kind of the job that probes a version: the stage's name (Prober.Register).
const probeKind = StageProbe

// ProbePayload is the payload of a probe job.
type ProbePayload struct {
	NodeID    uuid.UUID `json:"node_id"`
	VersionID uuid.UUID `json:"version_id"`
}

// NewVersionHook is what the composition root registers with files.OnVersionCreated: in the
// transaction that makes v current it starts v's run and enqueues its probe job (kind "probe",
// UniqueKey v.ID.String(), NodeID n.ID) at jobs.PriorityFrom(ctx, jobs.PriorityNormal). A version
// that already has a run (an old version restored) is probed again only when its probe stage is
// not done; its probe stage then goes back to pending.
func (r *Runs) NewVersionHook(q *jobs.Queue) func(ctx context.Context, tx pgx.Tx, n files.Node, v files.Version) error {
	return func(ctx context.Context, tx pgx.Tx, n files.Node, v files.Version) error {
		qq := db.New(tx)
		started, err := start(ctx, qq, n.ID, v.ID)
		if err != nil {
			return err
		}
		if !started {
			again, err := reprobe(ctx, qq, v.ID)
			if err != nil || !again {
				return err
			}
		}
		return enqueueProbe(ctx, q, tx, n.ID, v.ID, jobs.PriorityFrom(ctx, jobs.PriorityNormal))
	}
}

// reprobe puts the probe stage of an existing run back to pending unless it is done; true when
// the version must be probed again. The run's status follows (spec §10). Nothing is published:
// this runs inside another's transaction.
func reprobe(ctx context.Context, q *db.Queries, versionID uuid.UUID) (bool, error) {
	row, err := q.LockPipelineRun(ctx, versionID)
	if err != nil {
		return false, fmt.Errorf("pipeline: lock the run of version %s: %w", versionID, err)
	}
	stages, err := decodeStages(row.Stages)
	if err != nil {
		return false, err
	}
	if stages[StageProbe].State == Done {
		return false, nil
	}
	stages[StageProbe] = StageInfo{State: Pending, UpdatedAt: time.Now()}
	raw, err := encodeStages(stages)
	if err != nil {
		return false, err
	}
	if err := q.UpdatePipelineRun(ctx, db.UpdatePipelineRunParams{VersionID: versionID, Status: ComputeStatus(stages), Stages: raw}); err != nil {
		return false, fmt.Errorf("pipeline: update the run of version %s: %w", versionID, err)
	}
	return true, nil
}

func enqueueProbe(ctx context.Context, q *jobs.Queue, tx pgx.Tx, nodeID, versionID uuid.UUID, priority int) error {
	_, err := q.EnqueueTx(ctx, tx, jobs.EnqueueParams{
		Kind: probeKind, Payload: ProbePayload{NodeID: nodeID, VersionID: versionID}, Priority: priority,
		UniqueKey: versionID.String(), NodeID: &nodeID,
	})
	if err != nil {
		return fmt.Errorf("pipeline: enqueue the probe of version %s: %w", versionID, err)
	}
	return nil
}

// Backfill starts runs, with probe jobs at jobs.PriorityBackfill, for up to limit live files whose
// current version has no run (files stored before this plan). It returns how many it started.
// Each file gets a transaction of its own; one deleted meanwhile is skipped.
func (r *Runs) Backfill(ctx context.Context, q *jobs.Queue, limit int) (started int, err error) {
	rows, err := r.st.Queries().CurrentVersionsWithoutRun(ctx, int32(limit))
	if err != nil {
		return 0, fmt.Errorf("pipeline: versions without a run: %w", err)
	}
	for _, row := range rows {
		ok := false
		err := r.st.InTx(ctx, func(tx pgx.Tx, qq *db.Queries) error {
			var err error
			if ok, err = start(ctx, qq, row.NodeID, row.VersionID); err != nil || !ok {
				return err
			}
			return enqueueProbe(ctx, q, tx, row.NodeID, row.VersionID, jobs.PriorityBackfill)
		})
		if isForeignKeyViolation(err) {
			continue // the file or its version went away since the listing
		}
		if err != nil {
			return started, err
		}
		if ok {
			started++
		}
	}
	return started, nil
}

func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}
