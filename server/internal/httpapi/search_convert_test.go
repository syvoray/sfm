// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/httpapi/gen"
	"github.com/syvoray/sfm/server/internal/pipeline"
	"github.com/syvoray/sfm/server/internal/search"
)

func TestSearchResponseConversion(t *testing.T) {
	coverage, page := 0.5, 3
	node, chunk := uuid.New(), uuid.New()
	res := search.Result{
		Hits: []search.Hit{{NodeID: node, Score: 0.9, File: files.FileView{ID: node},
			Matches: []search.Match{{ChunkID: chunk, Kind: "content", Text: "reajuste", Locator: pipeline.Locator{Page: &page}, Score: 0.9}}}},
		Applied:  search.Filters{Tags: []string{"aluguel"}},
		Degraded: []search.Degraded{{Code: search.DegradedDense, Coverage: &coverage}},
		Timings:  map[string]time.Duration{"total": 12500 * time.Microsecond},
	}
	b, err := json.Marshal(searchResponse(res, func(v files.FileView) gen.File { return gen.File{Id: v.ID} }))
	if err != nil {
		t.Fatal(err)
	}
	const prefix = `{"applied_filters":{"tags":["aluguel"]},"degraded":[{"code":"dense_incomplete","coverage":0.5}],"hits":[{"file":{`
	if !strings.HasPrefix(string(b), prefix) {
		t.Errorf("json = %s", b)
	}
	for _, part := range []string{
		fmt.Sprintf(`"id":"%s"`, node),
		fmt.Sprintf(`"matches":[{"chunk_id":"%s","kind":"content","locator":{"page":3},"score":0.9,"text":"reajuste"}]`, chunk),
		`"inferred_filters":{}`, `"next_cursor":null`, `"timings_ms":{"total":12}`,
	} {
		if !strings.Contains(string(b), part) {
			t.Errorf("json lacks %s: %s", part, b)
		}
	}
	empty, _ := json.Marshal(searchResponse(search.Result{}, nil))
	if string(empty) != `{"applied_filters":{},"degraded":[],"hits":[],"inferred_filters":{},"next_cursor":null,"timings_ms":{}}` {
		t.Errorf("empty result = %s", empty)
	}
}

func TestSearchRequestConversion(t *testing.T) {
	space := uuid.New()
	off, on, limit, cursor := false, true, 5, "c"
	in, err := searchRequest(&gen.SearchRequest{Query: "q", SpaceIds: &[]uuid.UUID{space}, Limit: &limit, Cursor: &cursor, Understand: &off})
	if err != nil || in.Query != "q" || len(in.SpaceIDs) != 1 || in.SpaceIDs[0] != space || in.Limit != 5 || in.Cursor != "c" || !in.SkipUnderstanding {
		t.Errorf("request = %+v, %v", in, err)
	}
	for _, u := range []*bool{nil, &on} {
		if in, _ := searchRequest(&gen.SearchRequest{Query: "q", Understand: u}); in.SkipUnderstanding {
			t.Errorf("understand %v must let the server infer", u)
		}
	}
}
