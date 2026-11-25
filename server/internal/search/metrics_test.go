// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search_test

import (
	"context"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/index/indextest"
	"github.com/syvoray/sfm/server/internal/search"
)

func TestSearchRecordsMetrics(t *testing.T) {
	reg := prometheus.NewRegistry()
	m, err := search.NewMetrics(reg)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := search.NewMetrics(reg); err == nil {
		t.Error("registering twice on one registry must fail")
	}
	w := newWorld(t, search.Options{})
	svc := w.service(search.Options{Metrics: m}, w.Qdrant)
	w.add(t, indextest.CorpusFile{Name: "a.txt", Texts: []string{"budget"}})
	w.Fake.Down(ai.RoleRerank, true)
	if _, err := svc.Search(context.Background(), w.user, search.Request{Query: "budget"}); err != nil {
		t.Fatal(err)
	}
	const want = `
# HELP sfm_search_degraded_total Searches answered with a degraded notice, by notice.
# TYPE sfm_search_degraded_total counter
sfm_search_degraded_total{code="rerank_unavailable"} 1
`
	if err := testutil.GatherAndCompare(reg, strings.NewReader(want), "sfm_search_degraded_total"); err != nil {
		t.Error(err)
	}
	if n, err := testutil.GatherAndCount(reg, "sfm_search_stage_seconds"); err != nil || n < 5 {
		t.Errorf("stage series = %d, %v; want embed, retrieve, rerank, hydrate and total at least", n, err)
	}
}
