// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package jobs

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
)

// KindStats counts the jobs of one kind by state.
type KindStats struct {
	Kind                                  string
	Queued, Running, Parked, Failed, Done int64
	OldestQueued                          time.Duration // age of the oldest queued job that is due
}

// ParkedReason counts the parked jobs waiting for one reason.
type ParkedReason struct {
	Reason string
	Jobs   int64
}

// Stats describes the whole queue, every worker's jobs included.
type Stats struct {
	Kinds        []KindStats    // sorted by kind
	Parked       []ParkedReason // sorted by reason
	OldestQueued time.Duration  // the largest OldestQueued of all kinds
}

// Stats reads the queue's counts from the database.
func (q *Queue) Stats(ctx context.Context) (Stats, error) {
	qq := q.st.Queries()
	rows, err := qq.JobStateCounts(ctx)
	if err != nil {
		return Stats{}, fmt.Errorf("jobs: count jobs: %w", err)
	}
	var s Stats
	index := map[string]int{}
	for _, r := range rows {
		i, ok := index[r.Kind]
		if !ok {
			i = len(s.Kinds)
			index[r.Kind] = i
			s.Kinds = append(s.Kinds, KindStats{Kind: r.Kind})
		}
		k := &s.Kinds[i]
		switch r.State {
		case "queued":
			k.Queued = r.Jobs
			k.OldestQueued = time.Duration(r.OldestDueSeconds * float64(time.Second))
			s.OldestQueued = max(s.OldestQueued, k.OldestQueued)
		case "running":
			k.Running = r.Jobs
		case "parked":
			k.Parked = r.Jobs
		case "failed":
			k.Failed = r.Jobs
		case "done":
			k.Done = r.Jobs
		}
	}
	parked, err := qq.ParkedJobCounts(ctx)
	if err != nil {
		return Stats{}, fmt.Errorf("jobs: count parked jobs: %w", err)
	}
	for _, p := range parked {
		s.Parked = append(s.Parked, ParkedReason{Reason: p.ParkReason, Jobs: p.Jobs})
	}
	// The database orders text by its collation; byte order is the same everywhere.
	slices.SortFunc(s.Kinds, func(a, b KindStats) int { return strings.Compare(a.Kind, b.Kind) })
	slices.SortFunc(s.Parked, func(a, b ParkedReason) int { return strings.Compare(a.Reason, b.Reason) })
	return s, nil
}
