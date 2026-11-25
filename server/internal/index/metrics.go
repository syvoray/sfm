// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index

import (
	"context"
	"strconv"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// scrapeWait bounds the reads of one scrape.
const scrapeWait = 5 * time.Second

var (
	descPoints = prometheus.NewDesc("sfm_index_points", "Points of an index target.",
		[]string{"generation", "state"}, nil)
	descCoverage = prometheus.NewDesc("sfm_index_coverage", "Fraction of the points of an index target that have a dense vector.",
		[]string{"generation", "state"}, nil)
	descCursorLag = prometheus.NewDesc("sfm_index_cursor_lag", "Changes not yet applied to an index target.",
		[]string{"generation", "state"}, nil)
)

// targetCollector is the Collector of a Manager.
type targetCollector struct{ m *Manager }

// Collector reports, at each scrape, one series per target (labels generation and state), read
// from Postgres only:
//
//	sfm_index_points      gauge, "Points of an index target."
//	sfm_index_coverage    gauge, "Fraction of the points of an index target that have a dense vector."
//	sfm_index_cursor_lag  gauge, "Changes not yet applied to an index target."
//
// A scrape that cannot read Postgres reports none of them and logs why: an invalid metric would
// fail the whole scrape, and a missing series is safer than a wrong one.
func (m *Manager) Collector() prometheus.Collector { return targetCollector{m: m} }

func (c targetCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- descPoints
	ch <- descCoverage
	ch <- descCursorLag
}

func (c targetCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), scrapeWait)
	defer cancel()
	targets, err := c.m.catalog.List(ctx)
	if err != nil {
		c.m.d.Logger.Warn("index: reading the targets for metrics failed", "error", err.Error())
		return
	}
	head, err := c.m.d.Changes.Head(ctx, c.m.d.Store.Pool())
	if err != nil {
		c.m.d.Logger.Warn("index: reading the change log for metrics failed", "error", err.Error())
		return
	}
	for _, t := range targets {
		labels := []string{strconv.FormatInt(t.Generation, 10), string(t.State)}
		ch <- prometheus.MustNewConstMetric(descPoints, prometheus.GaugeValue, float64(t.PointsTotal), labels...)
		ch <- prometheus.MustNewConstMetric(descCoverage, prometheus.GaugeValue, t.Coverage(), labels...)
		ch <- prometheus.MustNewConstMetric(descCursorLag, prometheus.GaugeValue, float64(max(0, head-t.CursorSeq)), labels...)
	}
}
