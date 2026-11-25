// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/testutil"

	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/metrics"
)

func TestCollectorReportsTargets(t *testing.T) {
	ctx := context.Background()
	e, _, m := newManager(t)
	a, err := m.EnsureActive(ctx)
	if err != nil {
		t.Fatal(err)
	}
	d := e.AddFile(t, uuid.Nil, "a.txt", "um")
	e.Changes.Append(e.Space, d.NodeID, changes.NodeCreated)
	e.Changes.Append(e.Space, d.NodeID, changes.NodeUpdated)
	if _, err := m.Fill(ctx, a.ID, time.Minute); err != nil {
		t.Fatal(err)
	}
	if _, err := e.Store.Queries().RefreshIndexTargetStats(ctx, a.ID); err != nil {
		t.Fatal(err)
	}
	reg := prometheus.NewRegistry()
	reg.MustRegister(m.Collector())
	want := fmt.Sprintf(`
# HELP sfm_index_coverage Fraction of the points of an index target that have a dense vector.
# TYPE sfm_index_coverage gauge
sfm_index_coverage{generation="%[1]d",state="active"} 0
# HELP sfm_index_cursor_lag Changes not yet applied to an index target.
# TYPE sfm_index_cursor_lag gauge
sfm_index_cursor_lag{generation="%[1]d",state="active"} 2
# HELP sfm_index_points Points of an index target.
# TYPE sfm_index_points gauge
sfm_index_points{generation="%[1]d",state="active"} 2
`, a.Generation)
	if err := testutil.GatherAndCompare(reg, strings.NewReader(want), "sfm_index_coverage", "sfm_index_cursor_lag", "sfm_index_points"); err != nil {
		t.Error(err)
	}
}

// A scrape during which the index cannot read Postgres loses the index series only: every other
// metric is still served.
func TestCollectorFailureLeavesTheOtherMetrics(t *testing.T) {
	e, _, m := newManager(t)
	reg := metrics.New()
	reg.Registerer().MustRegister(m.Collector())
	e.Store.Close()
	rec := httptest.NewRecorder()
	reg.Handler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/metrics", nil))
	if body := rec.Body.String(); rec.Code != http.StatusOK || !strings.Contains(body, "sfm_build_info") || strings.Contains(body, "sfm_index_points") {
		t.Errorf("scrape = %d:\n%.300s\nwant 200 with the other metrics and no index series", rec.Code, body)
	}
}
