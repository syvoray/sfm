// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package ai

import (
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Outcomes of sfm_ai_requests_total.
const (
	outcomeOK          = "ok"
	outcomeError       = "error"
	outcomeUnavailable = "unavailable"
	outcomeBudget      = "budget"
)

// aiMetrics are the metrics of spec §17; connection is the connection's name.
type aiMetrics struct {
	requests  *prometheus.CounterVec
	duration  *prometheus.HistogramVec
	tokens    *prometheus.CounterVec
	audio     *prometheus.CounterVec
	documents *prometheus.CounterVec
	cost      *prometheus.CounterVec
	available *availableCollector
}

func newMetrics(s *Service) *aiMetrics {
	return &aiMetrics{
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "sfm_ai_requests_total",
			Help: "AI calls by role, connection and outcome."}, []string{"role", "connection", "outcome"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{Name: "sfm_ai_request_duration_seconds",
			Help: "Duration of AI calls that reached the provider.", Buckets: prometheus.ExponentialBuckets(0.05, 2, 12)},
			[]string{"role", "connection"}),
		tokens: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "sfm_ai_tokens_total",
			Help: "Tokens metered by role and connection."}, []string{"role", "connection", "direction"}),
		audio: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "sfm_ai_audio_seconds_total",
			Help: "Seconds of audio transcribed."}, []string{"connection"}),
		documents: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "sfm_ai_documents_total",
			Help: "Documents scored by the reranker."}, []string{"connection"}),
		cost: prometheus.NewCounterVec(prometheus.CounterOpts{Name: "sfm_ai_estimated_cost_dollars_total",
			Help: "Estimated cost of AI calls in US dollars."}, []string{"role", "connection"}),
		available: &availableCollector{s: s, desc: prometheus.NewDesc("sfm_ai_role_available",
			"Whether each AI role is available (1) or not (0).", []string{"role"}, nil)},
	}
}

// Collectors are the AI metrics; the composition root registers them with
// metrics.Registry.Registerer() (contract §3.1).
func (s *Service) Collectors() []prometheus.Collector {
	m := s.metrics
	return []prometheus.Collector{m.requests, m.duration, m.tokens, m.audio, m.documents, m.cost, m.available}
}

func (m *aiMetrics) outcome(role Role, conn, outcome string) {
	m.requests.WithLabelValues(string(role), conn, outcome).Inc()
}

func (m *aiMetrics) took(role Role, conn string, d time.Duration) {
	m.duration.WithLabelValues(string(role), conn).Observe(d.Seconds())
}

// metered counts what one answered call used; a negative count is zero (a counter never decreases).
func (m *aiMetrics) metered(role Role, conn string, u Usage, cost *float64) {
	u = nonNegative(u)
	switch UnitOf(role) {
	case UnitAudioSeconds:
		m.audio.WithLabelValues(conn).Add(u.AudioSeconds)
	case UnitDocuments:
		m.documents.WithLabelValues(conn).Add(float64(u.Documents))
	}
	if u.InputTokens > 0 || u.OutputTokens > 0 || UnitOf(role) == UnitTokens {
		m.tokens.WithLabelValues(string(role), conn, "input").Add(float64(u.InputTokens))
		m.tokens.WithLabelValues(string(role), conn, "output").Add(float64(u.OutputTokens))
	}
	if cost != nil && *cost > 0 {
		m.cost.WithLabelValues(string(role), conn).Add(*cost)
	}
}

// availableCollector reads the snapshot at every scrape.
type availableCollector struct {
	s    *Service
	desc *prometheus.Desc
}

func (c *availableCollector) Describe(ch chan<- *prometheus.Desc) { ch <- c.desc }

func (c *availableCollector) Collect(ch chan<- prometheus.Metric) {
	for _, st := range c.s.Statuses() {
		v := 0.0
		if st.Available {
			v = 1
		}
		ch <- prometheus.MustNewConstMetric(c.desc, prometheus.GaugeValue, v, string(st.Role))
	}
}
