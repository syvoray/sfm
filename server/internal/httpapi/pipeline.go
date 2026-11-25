// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

// pipelineStatus converts the files view to the contract type; nil stays nil, and an empty
// reason is left out.
func pipelineStatus(v *files.PipelineView) *gen.PipelineStatus {
	if v == nil {
		return nil
	}
	stages := make(map[string]gen.PipelineStage, len(v.Stages))
	for name, s := range v.Stages {
		stage := gen.PipelineStage{State: gen.PipelineStageState(s.State), UpdatedAt: s.UpdatedAt}
		if s.Reason != "" {
			reason := s.Reason
			stage.Reason = &reason
		}
		stages[name] = stage
	}
	return &gen.PipelineStatus{VersionId: v.VersionID, Status: gen.PipelineStatusStatus(v.Status), Stages: stages}
}
