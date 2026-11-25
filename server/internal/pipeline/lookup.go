// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/files"
)

// Lookup is the files.PipelineLookup the composition root installs (files cannot import pipeline:
// pipeline already imports files). Versions without a run are left out.
func (r *Runs) Lookup(ctx context.Context, versionIDs []uuid.UUID) (map[uuid.UUID]files.PipelineView, error) {
	out := make(map[uuid.UUID]files.PipelineView, len(versionIDs))
	if len(versionIDs) == 0 {
		return out, nil
	}
	rows, err := r.st.Queries().ListPipelineRuns(ctx, versionIDs)
	if err != nil {
		return nil, fmt.Errorf("pipeline: list runs: %w", err)
	}
	for _, row := range rows {
		stages, err := decodeStages(row.Stages)
		if err != nil {
			return nil, err
		}
		view := files.PipelineView{VersionID: row.VersionID, Status: row.Status,
			Stages: make(map[string]files.PipelineStageView, len(stages))}
		for name, s := range stages {
			view.Stages[name] = files.PipelineStageView{State: string(s.State), Reason: s.Reason, UpdatedAt: s.UpdatedAt}
		}
		out[row.VersionID] = view
	}
	return out, nil
}
