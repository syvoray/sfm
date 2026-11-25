// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
)

// Passages runs the same pipeline as Search without query understanding and without pages, and
// returns the best passages across files, best first, at most limit (spec §13.4, for P07).
func (s *Service) Passages(ctx context.Context, p auth.Principal, query string, spaceIDs []uuid.UUID, filters Filters, limit int) ([]Passage, []Degraded, error) {
	query = strings.TrimSpace(query)
	if query == "" {
		return nil, nil, apperr.New(apperr.Invalid, "query_empty", "type something to search for")
	}
	if limit <= 0 {
		limit = defaultLimit
	}
	spaces, err := s.readableSpaces(ctx, p, spaceIDs)
	if err != nil || len(spaces) == 0 {
		return nil, nil, err
	}
	ranked, degraded, _, _, err := s.rank(ctx, query, spaces, filters, nil, map[string]time.Duration{})
	if err != nil {
		return nil, nil, err
	}
	if err := s.strict(degraded); err != nil {
		return nil, nil, err
	}
	var nodes []uuid.UUID
	seen := map[uuid.UUID]bool{}
	for _, c := range ranked {
		if !seen[c.NodeID] {
			seen[c.NodeID] = true
			nodes = append(nodes, c.NodeID)
		}
	}
	visible := map[uuid.UUID]bool{}
	if len(nodes) > 0 {
		views, err := s.d.Files.Hydrate(ctx, p, nodes)
		if err != nil {
			return nil, nil, fmt.Errorf("search: hydrate the passages: %w", err)
		}
		for _, v := range views {
			visible[v.ID] = true
		}
	}
	var out []Passage
	for _, c := range ranked {
		if len(out) == limit {
			break
		}
		if visible[c.NodeID] {
			out = append(out, Passage{
				NodeID: c.NodeID, ChunkID: c.ChunkID, FileName: c.Name, Title: c.Title, Kind: c.Kind,
				Text: c.Text, Locator: c.Locator, Score: c.Score,
			})
		}
	}
	return out, degraded, nil
}

// strict refuses a degraded result when SFM_SEARCH_STRICT is on.
func (s *Service) strict(degraded []Degraded) error {
	if s.o.Strict && len(degraded) > 0 {
		return apperr.New(apperr.Unavailable, "search_degraded",
			"search is degraded ("+degraded[0].Code+") and this server is set to refuse degraded results")
	}
	return nil
}
