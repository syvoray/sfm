// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package jobs_test

import (
	"context"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/syvoray/sfm/server/internal/jobs"
	"github.com/syvoray/sfm/server/internal/metrics"
)

func scrape(t *testing.T, r *metrics.Registry) string {
	t.Helper()
	rec := httptest.NewRecorder()
	r.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	return rec.Body.String()
}

func TestCollectorsExposeTheQueue(t *testing.T) {
	st, dsn := newStore(t)
	q := jobs.New(st, dsn, fastOptions())
	q.Register("m", func(context.Context, jobs.Job) error { return nil }, jobs.KindOptions{})
	q.Register("p", func(context.Context, jobs.Job) error { return jobs.Park("model:vision") }, jobs.KindOptions{})
	reg := metrics.New()
	reg.Registerer().MustRegister(q.Collector(), q.StatsCollector())
	m := enqueue(t, q, jobs.EnqueueParams{Kind: "m"})
	p := enqueue(t, q, jobs.EnqueueParams{Kind: "p"})
	start(t, q)
	waitState(t, st, m, "done")
	waitState(t, st, p, "parked")
	waitFor(t, "the cleanup schedule", func() bool {
		_, err := st.Queries().GetSchedule(context.Background(), "jobs-cleanup")
		return err == nil
	})
	out := scrape(t, reg)
	for _, want := range []string{
		`sfm_job_attempts_total{kind="m",outcome="done"} 1`,
		`sfm_job_attempts_total{kind="p",outcome="parked"} 1`,
		`sfm_job_duration_seconds_count{kind="m"} 1`,
		`sfm_jobs{kind="m",state="done"} 1`,
		`sfm_jobs{kind="m",state="queued"} 0`,
		`sfm_jobs{kind="p",state="parked"} 1`,
		`sfm_jobs_parked{reason="model:vision"} 1`,
		`sfm_jobs_oldest_queued_seconds{kind="m"} 0`,
		`sfm_scheduled_runs_total{name="jobs-cleanup",outcome="ok"} 1`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s", want)
		}
	}
}
