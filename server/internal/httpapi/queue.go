// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"context"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
	"github.com/syvoray/sfm/server/internal/jobs"
)

// AdminQueue is the queue part of the admin area; API embeds it.
type AdminQueue struct{ Queue *jobs.Queue }

// GetQueueStats is GET /v1/admin/queue.
func (a AdminQueue) GetQueueStats(ctx context.Context, _ gen.GetQueueStatsRequestObject) (gen.GetQueueStatsResponseObject, error) {
	if _, err := auth.RequireAdmin(ctx); err != nil {
		return nil, err
	}
	if a.Queue == nil {
		return nil, apperr.New(apperr.Unavailable, "queue_unavailable", "the job queue is not available")
	}
	s, err := a.Queue.Stats(ctx)
	if err != nil {
		return nil, err
	}
	out := gen.GetQueueStats200JSONResponse{
		Kinds:               make([]gen.QueueKindStats, 0, len(s.Kinds)),
		Parked:              make([]gen.QueueParkedReason, 0, len(s.Parked)),
		OldestQueuedSeconds: s.OldestQueued.Seconds(),
	}
	for _, k := range s.Kinds {
		out.Kinds = append(out.Kinds, gen.QueueKindStats{
			Kind: k.Kind, Queued: k.Queued, Running: k.Running, Parked: k.Parked, Failed: k.Failed, Done: k.Done,
			OldestQueuedSeconds: k.OldestQueued.Seconds(),
		})
	}
	for _, p := range s.Parked {
		out.Parked = append(out.Parked, gen.QueueParkedReason{Reason: p.Reason, Jobs: p.Jobs})
	}
	return out, nil
}
