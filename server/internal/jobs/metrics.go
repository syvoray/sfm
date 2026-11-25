// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package jobs

import (
	"context"
	"log/slog"
	"time"

	"github.com/prometheus/client_golang/prometheus"
)

// Outcomes of an attempt in sfm_job_attempts_total.
const (
	outcomeDone        = "done"
	outcomeRetry       = "retry"
	outcomeFailed      = "failed"
	outcomeParked      = "parked"
	outcomeInterrupted = "interrupted"
)

// queueMetrics counts what this process did with the queue.
type queueMetrics struct {
	attempts  *prometheus.CounterVec
	duration  *prometheus.HistogramVec
	reclaimed *prometheus.CounterVec
	scheduled *prometheus.CounterVec
}

func newQueueMetrics() *queueMetrics {
	return &queueMetrics{
		attempts: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "sfm_job_attempts_total",
			Help: "Job attempts run by this process, by kind and outcome (done, retry, failed, parked, interrupted).",
		}, []string{"kind", "outcome"}),
		duration: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "sfm_job_duration_seconds",
			Help:    "Time the handler of a job attempt took, by kind.",
			Buckets: []float64{.05, .1, .25, .5, 1, 2.5, 5, 10, 30, 60, 300, 900, 3600},
		}, []string{"kind"}),
		reclaimed: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "sfm_jobs_reclaimed_total",
			Help: "Running jobs of lost workers that this process returned to the queue, by kind.",
		}, []string{"kind"}),
		scheduled: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "sfm_scheduled_runs_total",
			Help: "Runs of periodic tasks in this process, by task and outcome (ok, error).",
		}, []string{"name", "outcome"}),
	}
}

func (m *queueMetrics) Describe(ch chan<- *prometheus.Desc) {
	m.attempts.Describe(ch)
	m.duration.Describe(ch)
	m.reclaimed.Describe(ch)
	m.scheduled.Describe(ch)
}

func (m *queueMetrics) Collect(ch chan<- prometheus.Metric) {
	m.attempts.Collect(ch)
	m.duration.Collect(ch)
	m.reclaimed.Collect(ch)
	m.scheduled.Collect(ch)
}

// Collector exposes what this process did: sfm_job_attempts_total{kind,outcome} (outcome done,
// retry, failed, parked, interrupted), sfm_job_duration_seconds{kind}, sfm_jobs_reclaimed_total{kind}
// and sfm_scheduled_runs_total{name,outcome} (outcome ok, error).
func (q *Queue) Collector() prometheus.Collector { return q.metrics }

// count records how an attempt ended. It runs before the outcome is written, so whoever sees the
// job's new state also sees the attempt counted.
func (q *Queue) count(j Job, outcome string) {
	q.metrics.attempts.WithLabelValues(j.Kind, outcome).Inc()
}

var (
	jobsDesc = prometheus.NewDesc("sfm_jobs",
		"Jobs in the queue (all workers), by kind and state.", []string{"kind", "state"}, nil)
	oldestQueuedDesc = prometheus.NewDesc("sfm_jobs_oldest_queued_seconds",
		"Age of the oldest queued job that is due, by kind.", []string{"kind"}, nil)
	parkedDesc = prometheus.NewDesc("sfm_jobs_parked",
		"Parked jobs, by the reason they wait for.", []string{"reason"}, nil)
)

// statsTimeout bounds the queries of one scrape.
const statsTimeout = 2 * time.Second

type statsCollector struct{ q *Queue }

// StatsCollector reads Stats at scrape time: sfm_jobs{kind,state} (all five states of every kind
// present), sfm_jobs_oldest_queued_seconds{kind} and sfm_jobs_parked{reason}.
func (q *Queue) StatsCollector() prometheus.Collector { return statsCollector{q: q} }

func (c statsCollector) Describe(ch chan<- *prometheus.Desc) {
	ch <- jobsDesc
	ch <- oldestQueuedDesc
	ch <- parkedDesc
}

// Collect emits nothing when the statistics cannot be read: a missing series is safer than a
// zero that looks like an empty queue.
func (c statsCollector) Collect(ch chan<- prometheus.Metric) {
	ctx, cancel := context.WithTimeout(context.Background(), statsTimeout)
	defer cancel()
	s, err := c.q.Stats(ctx)
	if err != nil {
		c.q.opts.Logger.Warn("reading the queue statistics for metrics failed", slog.String("error", err.Error()))
		return
	}
	for _, k := range s.Kinds {
		for _, n := range []struct {
			state string
			jobs  int64
		}{{"queued", k.Queued}, {"running", k.Running}, {"parked", k.Parked}, {"failed", k.Failed}, {"done", k.Done}} {
			ch <- prometheus.MustNewConstMetric(jobsDesc, prometheus.GaugeValue, float64(n.jobs), k.Kind, n.state)
		}
		ch <- prometheus.MustNewConstMetric(oldestQueuedDesc, prometheus.GaugeValue, k.OldestQueued.Seconds(), k.Kind)
	}
	for _, p := range s.Parked {
		ch <- prometheus.MustNewConstMetric(parkedDesc, prometheus.GaugeValue, float64(p.Jobs), p.Reason)
	}
}
