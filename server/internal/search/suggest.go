// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// Suggest returns up to limit files (default 8, at most 20) whose names contain q, accents and case
// ignored, names that start with q first; when there are fewer, the closest names by trigram word
// similarity complete the list (small typos). %, _ and \ in q are literal, and so is what folding
// turns into them: the query escapes q after folding it. apperr.Invalid "query_empty" for a blank q.
func (s *Service) Suggest(ctx context.Context, p auth.Principal, q string, limit int) ([]files.FileView, error) {
	q = strings.TrimSpace(q)
	if q == "" {
		return nil, apperr.New(apperr.Invalid, "query_empty", "type something to search for")
	}
	if limit <= 0 {
		limit = defaultSuggest
	}
	limit = min(limit, maxSuggest)
	spaces, err := s.d.Files.AccessibleSpaces(ctx, p.UserID)
	if err != nil {
		return nil, fmt.Errorf("search: readable spaces: %w", err)
	}
	if len(spaces) == 0 {
		return []files.FileView{}, nil
	}
	ids, err := s.d.Queries.SuggestFilesBySubstring(ctx, db.SuggestFilesBySubstringParams{
		SpaceIds: spaces, Pattern: q, MaxRows: int32(limit),
	})
	if err != nil {
		return nil, fmt.Errorf("search: names that contain the text: %w", err)
	}
	if len(ids) < limit {
		// A text without a letter or a digit has no trigram and finds nothing here: "%" never lists
		// every file.
		near, err := s.d.Queries.SuggestFilesBySimilarity(ctx, db.SuggestFilesBySimilarityParams{
			SpaceIds: spaces, Query: q, MaxRows: int32(limit),
		})
		if err != nil {
			return nil, fmt.Errorf("search: similar names: %w", err)
		}
		for _, id := range near {
			if len(ids) < limit && !slices.Contains(ids, id) {
				ids = append(ids, id)
			}
		}
	}
	return s.views(ctx, p, ids)
}

// views hydrates ids, in their order; what Hydrate does not return is left out.
func (s *Service) views(ctx context.Context, p auth.Principal, ids []uuid.UUID) ([]files.FileView, error) {
	out := []files.FileView{}
	if len(ids) == 0 {
		return out, nil
	}
	found, err := s.d.Files.Hydrate(ctx, p, ids)
	if err != nil {
		return nil, fmt.Errorf("search: hydrate: %w", err)
	}
	byID := make(map[uuid.UUID]files.FileView, len(found))
	for _, v := range found {
		byID[v.ID] = v
	}
	for _, id := range ids {
		if v, ok := byID[id]; ok {
			out = append(out, v)
		}
	}
	return out, nil
}
