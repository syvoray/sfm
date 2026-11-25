// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"github.com/prometheus/client_golang/prometheus"
)

// Metrics records search outcomes. A nil *Metrics records nothing.
type Metrics struct {
	stages   *prometheus.HistogramVec
	degraded *prometheus.CounterVec
}

// NewMetrics registers on reg (P01's metrics.Registry.Registerer()):
//
//	sfm_search_stage_seconds   histogram, label stage, "Time spent in each stage of a search."
//	                           One observation per stage present in Result.Timings of a first page.
//	sfm_search_degraded_total  counter, label code, "Searches answered with a degraded notice, by notice."
func NewMetrics(reg prometheus.Registerer) (*Metrics, error) {
	m := &Metrics{
		stages: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: "sfm_search_stage_seconds", Help: "Time spent in each stage of a search.",
			Buckets: prometheus.ExponentialBuckets(0.005, 2, 12),
		}, []string{"stage"}),
		degraded: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "sfm_search_degraded_total", Help: "Searches answered with a degraded notice, by notice.",
		}, []string{"code"}),
	}
	for _, c := range []prometheus.Collector{m.stages, m.degraded} {
		if err := reg.Register(c); err != nil {
			return nil, err
		}
	}
	return m, nil
}

// observe records the stages and the notices of a first page.
func (m *Metrics) observe(res Result) {
	if m == nil {
		return
	}
	for stage, d := range res.Timings {
		m.stages.WithLabelValues(stage).Observe(d.Seconds())
	}
	for _, d := range res.Degraded {
		m.degraded.WithLabelValues(d.Code).Inc()
	}
}
