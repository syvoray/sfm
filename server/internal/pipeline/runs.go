// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/syvoray/sfm/server/internal/events"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// Publisher is the part of *events.Hub that Runs uses.
type Publisher interface{ Publish(events.Event) }

// Runs keeps the pipeline run of each file version.
type Runs struct {
	st  *store.Store
	fs  *files.Service
	pub Publisher
	log *slog.Logger

	mu         sync.Mutex
	afterProbe []func(ctx context.Context, nodeID, versionID uuid.UUID, p Probe) error
}

// NewRuns returns the runs over st; fs finds the space of a node for the progress events.
func NewRuns(st *store.Store, fs *files.Service, pub Publisher, log *slog.Logger) *Runs {
	return &Runs{st: st, fs: fs, pub: pub, log: log}
}

// Start creates the run for a new version with only the probe stage pending.
func (r *Runs) Start(ctx context.Context, tx pgx.Tx, nodeID, versionID uuid.UUID) error {
	_, err := start(ctx, db.New(tx), nodeID, versionID)
	return err
}

// start inserts the run of a version with only the probe stage pending; false when the version
// already has a run.
func start(ctx context.Context, q *db.Queries, nodeID, versionID uuid.UUID) (bool, error) {
	stages, err := encodeStages(map[string]StageInfo{StageProbe: {State: Pending, UpdatedAt: time.Now()}})
	if err != nil {
		return false, err
	}
	n, err := q.InsertPipelineRun(ctx, db.InsertPipelineRunParams{VersionID: versionID, NodeID: nodeID, Stages: stages})
	if err != nil {
		return false, fmt.Errorf("pipeline: start the run of version %s: %w", versionID, err)
	}
	return n == 1, nil
}

// AddStages registers further stages for a run (P05 calls it after probe, with the stages that
// apply to the media kind).
func (r *Runs) AddStages(ctx context.Context, versionID uuid.UUID, stages map[string]StageState) error {
	return r.update(ctx, versionID, func(m map[string]StageInfo, now time.Time) {
		for name, state := range stages {
			m[name] = StageInfo{State: state, UpdatedAt: now}
		}
	})
}

// SetStage updates one stage, recomputes Status (spec §10) and publishes pipeline.progress.
func (r *Runs) SetStage(ctx context.Context, versionID uuid.UUID, stage string, state StageState, reason string) error {
	return r.update(ctx, versionID, func(m map[string]StageInfo, now time.Time) {
		m[stage] = StageInfo{State: state, Reason: reason, UpdatedAt: now}
	})
}

// update changes the stages of a run under its row lock and, after the commit, publishes the
// new state to the members of the node's space.
func (r *Runs) update(ctx context.Context, versionID uuid.UUID, change func(stages map[string]StageInfo, now time.Time)) error {
	var run Run
	err := r.st.InTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		var err error
		run, err = updateRun(ctx, q, versionID, change)
		return err
	})
	if err != nil {
		return err
	}
	r.publish(ctx, run)
	return nil
}

// updateRun locks the run of versionID in q's transaction, applies change and stores the result.
func updateRun(ctx context.Context, q *db.Queries, versionID uuid.UUID, change func(stages map[string]StageInfo, now time.Time)) (Run, error) {
	row, err := q.LockPipelineRun(ctx, versionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Run{}, fmt.Errorf("%w (version %s)", ErrNoRun, versionID)
	}
	if err != nil {
		return Run{}, fmt.Errorf("pipeline: lock the run of version %s: %w", versionID, err)
	}
	stages, err := decodeStages(row.Stages)
	if err != nil {
		return Run{}, err
	}
	change(stages, time.Now())
	run := Run{VersionID: versionID, NodeID: row.NodeID, Status: ComputeStatus(stages), Stages: stages}
	raw, err := encodeStages(stages)
	if err != nil {
		return Run{}, err
	}
	if err := q.UpdatePipelineRun(ctx, db.UpdatePipelineRunParams{VersionID: versionID, Status: run.Status, Stages: raw}); err != nil {
		return Run{}, fmt.Errorf("pipeline: update the run of version %s: %w", versionID, err)
	}
	return run, nil
}

// addStagesTx is AddStages in the caller's transaction. No event is published: the stages show
// with the run's next published change.
func (r *Runs) addStagesTx(ctx context.Context, tx pgx.Tx, versionID uuid.UUID, stages map[string]StageState) error {
	_, err := updateRun(ctx, db.New(tx), versionID, func(m map[string]StageInfo, now time.Time) {
		for name, state := range stages {
			m[name] = StageInfo{State: state, UpdatedAt: now}
		}
	})
	return err
}

// setStageTx is SetStage in the caller's transaction, without the event (see addStagesTx).
func (r *Runs) setStageTx(ctx context.Context, tx pgx.Tx, versionID uuid.UUID, stage string, state StageState, reason string) error {
	_, err := updateRun(ctx, db.New(tx), versionID, func(m map[string]StageInfo, now time.Time) {
		m[stage] = StageInfo{State: state, Reason: reason, UpdatedAt: now}
	})
	return err
}

// progress is the data of a pipeline.progress event.
type progress struct {
	NodeID    uuid.UUID           `json:"node_id"`
	VersionID uuid.UUID           `json:"version_id"`
	Status    string              `json:"status"`
	Stages    map[string]stageDoc `json:"stages"`
}

func (r *Runs) publish(ctx context.Context, run Run) {
	n, err := r.fs.Node(ctx, run.NodeID)
	if err != nil {
		r.log.Warn("pipeline progress not published: reading the node failed",
			slog.String("node_id", run.NodeID.String()), slog.String("error", err.Error()))
		return
	}
	space := n.SpaceID
	r.pub.Publish(events.Event{Type: "pipeline.progress", SpaceID: &space, Data: progress{
		NodeID: run.NodeID, VersionID: run.VersionID, Status: run.Status, Stages: stageDocs(run.Stages),
	}})
}

// Get returns the run of a version; false when it has none.
func (r *Runs) Get(ctx context.Context, versionID uuid.UUID) (Run, bool, error) {
	return getRun(ctx, r.st.Queries(), versionID)
}

// getRun is Get on any connection, so that a transaction reads the run it works with.
func getRun(ctx context.Context, q *db.Queries, versionID uuid.UUID) (Run, bool, error) {
	row, err := q.GetPipelineRun(ctx, versionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Run{}, false, nil
	}
	if err != nil {
		return Run{}, false, fmt.Errorf("pipeline: get the run of version %s: %w", versionID, err)
	}
	stages, err := decodeStages(row.Stages)
	if err != nil {
		return Run{}, false, err
	}
	return Run{VersionID: row.VersionID, NodeID: row.NodeID, Status: row.Status, Stages: stages}, true, nil
}

// AfterProbe lets a later plan react when probe finishes; P05 registers the function that plans
// the AI stages. The functions run in registration order, before the probe stage is done.
func (r *Runs) AfterProbe(fn func(ctx context.Context, nodeID, versionID uuid.UUID, p Probe) error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.afterProbe = append(r.afterProbe, fn)
}

func (r *Runs) afterProbeHooks() []func(ctx context.Context, nodeID, versionID uuid.UUID, p Probe) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]func(context.Context, uuid.UUID, uuid.UUID, Probe) error(nil), r.afterProbe...)
}

var runsDesc = prometheus.NewDesc("sfm_pipeline_runs", "Pipeline runs of file versions, by status.", []string{"status"}, nil)

// scrapeTimeout bounds the query of one scrape.
const scrapeTimeout = 2 * time.Second

type runsCollector struct{ r *Runs }

// Collector exposes sfm_pipeline_runs{status}, read from the database at scrape time.
func (r *Runs) Collector() prometheus.Collector { return runsCollector{r: r} }

func (c runsCollector) Describe(ch chan<- *prometheus.Desc) { ch <- runsDesc }

// Collect emits every status, zero included; nothing when the counts cannot be read.
func (c runsCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), scrapeTimeout)
	defer cancel()
	rows, err := c.r.st.Queries().PipelineStatusCounts(ctx)
	if err != nil {
		c.r.log.Warn("reading the pipeline run counts for metrics failed", slog.String("error", err.Error()))
		return
	}
	counts := map[string]int64{}
	for _, row := range rows {
		counts[row.Status] = row.Runs
	}
	for _, status := range []string{StatusProcessing, StatusReady, StatusPartial} {
		ch <- prometheus.MustNewConstMetric(runsDesc, prometheus.GaugeValue, float64(counts[status]), status)
	}
}
