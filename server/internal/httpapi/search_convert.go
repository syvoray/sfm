// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/search"
)

// searchResponse converts a result. Lists are never null, timings are whole milliseconds and an
// empty NextCursor is null.
func searchResponse(res search.Result, file func(files.FileView) gen.File) gen.SearchResponse {
	out := gen.SearchResponse{
		AppliedFilters: search.FiltersToAPI(res.Applied), InferredFilters: search.FiltersToAPI(res.Inferred),
		Hits: make([]gen.SearchHit, 0, len(res.Hits)), Degraded: make([]gen.Degraded, 0, len(res.Degraded)),
		TimingsMs: make(map[string]int64, len(res.Timings)),
	}
	for _, h := range res.Hits {
		hit := gen.SearchHit{File: file(h.File), Score: h.Score, Matches: make([]gen.SearchMatch, 0, len(h.Matches))}
		for _, m := range h.Matches {
			hit.Matches = append(hit.Matches, gen.SearchMatch{
				ChunkId: m.ChunkID, Kind: gen.SearchMatchKind(m.Kind), Text: m.Text, Locator: locatorToAPI(m.Locator), Score: m.Score,
			})
		}
		out.Hits = append(out.Hits, hit)
	}
	for _, d := range res.Degraded {
		out.Degraded = append(out.Degraded, gen.Degraded{Code: gen.DegradedCode(d.Code), Coverage: d.Coverage})
	}
	for k, d := range res.Timings {
		out.TimingsMs[k] = d.Milliseconds()
	}
	if res.NextCursor != "" {
		c := res.NextCursor
		out.NextCursor = &c
	}
	return out
}

// locatorToAPI copies a passage's locator field by field.
func locatorToAPI(l pipeline.Locator) gen.Locator {
	var out gen.Locator
	if l.Page != nil {
		page := int32(*l.Page)
		out.Page = &page
	}
	out.StartMs, out.EndMs = l.StartMS, l.EndMS
	if l.NoteID != nil {
		id := *l.NoteID
		out.NoteId = &id
	}
	return out
}
