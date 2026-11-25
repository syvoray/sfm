// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package search

import (
	"context"
	"errors"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/syvoray/sfm/server/internal/apperr"
)

// askOutcomes are the values of sfm_ask_requests_total's outcome label: a closed set, so that
// neither the question nor the user nor the model ever becomes a label.
var askOutcomes = []string{AskOutcomeAnswered, AskOutcomeNoSources, "rejected", "unavailable", "failed", "cancelled"}

// askDurationBuckets are the buckets of sfm_ask_duration_seconds: a model loaded on demand, or one
// that reasons, can take minutes.
var askDurationBuckets = []float64{0.1, 0.25, 0.5, 1, 2.5, 5, 10, 20, 40, 80, 160}

// AskMetrics holds the Prometheus collectors of Ask. Its methods are safe on a nil receiver.
type AskMetrics struct {
	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
	inFlight prometheus.Gauge
	dropped  prometheus.Counter
	uncited  prometheus.Counter
	unknown  prometheus.Counter
}

// NewAskMetrics creates the collectors and registers them on reg.
func NewAskMetrics(reg prometheus.Registerer) *AskMetrics {
	m := &AskMetrics{
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "sfm_ask_requests_total",
			Help: "Questions by outcome: answered, no_sources, rejected, unavailable, failed or cancelled.",
		}, []string{"outcome"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "sfm_ask_duration_seconds",
			Help:    "Time spent per phase of a question: retrieval, first_delta (until the first piece of the answer) and total.",
			Buckets: askDurationBuckets,
		}, []string{"phase"}),
		inFlight: prometheus.NewGauge(prometheus.GaugeOpts{
			Name: "sfm_ask_in_flight",
			Help: "Questions being answered right now.",
		}),
		dropped: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "sfm_ask_passages_dropped_total",
			Help: "Retrieved passages left out of the prompt because the chat model's context window was too small.",
		}),
		uncited: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "sfm_ask_answers_without_citation_total",
			Help: "Answers that cited none of their sources.",
		}),
		unknown: prometheus.NewCounter(prometheus.CounterOpts{
			Name: "sfm_ask_unknown_citations_total",
			Help: "Citation numbers in answers that matched no source.",
		}),
	}
	for _, o := range askOutcomes {
		m.requests.WithLabelValues(o) // every outcome is a series from the start, at zero
	}
	reg.MustRegister(m.requests, m.duration, m.inFlight, m.dropped, m.uncited, m.unknown)
	return m
}

// finish counts one call by outcome and, for a call that ended in done, its total time.
func (m *AskMetrics) finish(start time.Time, outcome string) {
	if m == nil {
		return
	}
	m.requests.WithLabelValues(outcome).Inc()
	if outcome == AskOutcomeAnswered || outcome == AskOutcomeNoSources {
		m.duration.WithLabelValues("total").Observe(time.Since(start).Seconds())
	}
}

// phase observes the time since a phase began: retrieval or first_delta.
func (m *AskMetrics) phase(name string, since time.Time) {
	if m == nil {
		return
	}
	m.duration.WithLabelValues(name).Observe(time.Since(since).Seconds())
}

// flight adds delta to the questions being answered.
func (m *AskMetrics) flight(delta float64) {
	if m == nil {
		return
	}
	m.inFlight.Add(delta)
}

// droppedPassages counts passages left out of the prompt.
func (m *AskMetrics) droppedPassages(n int) {
	if m == nil || n <= 0 {
		return
	}
	m.dropped.Add(float64(n))
}

// citations counts an answer that cited no source, and the cited numbers that are no source.
func (m *AskMetrics) citations(valid []int, unknown int) {
	if m == nil {
		return
	}
	if len(valid) == 0 {
		m.uncited.Inc()
	}
	m.unknown.Add(float64(unknown))
}

// askOutcome names the outcome of one Ask call for the requests counter. started says whether
// the sources were already sent; done is the outcome of a successful call. No error and no
// outcome is a call that panicked: failed.
func askOutcome(err error, started bool, done string) string {
	var ae *apperr.Error
	switch {
	case err == nil && done == "":
		return "failed"
	case err == nil:
		return done
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case started || !errors.As(err, &ae):
		return "failed"
	case ae.Kind == apperr.Unavailable:
		return "unavailable"
	}
	return "rejected"
}
