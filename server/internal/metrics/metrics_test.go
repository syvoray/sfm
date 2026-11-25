// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package metrics_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/syvoray/sfm/server/internal/metrics"
)

func scrape(t *testing.T, r *metrics.Registry) string {
	t.Helper()
	rec := httptest.NewRecorder()
	r.Handler().ServeHTTP(rec, httptest.NewRequest("GET", "/metrics", nil))
	return rec.Body.String()
}

func TestBuildInfo(t *testing.T) {
	if out := scrape(t, metrics.New()); !strings.Contains(out, `sfm_build_info{commit="unknown",version="dev"} 1`) {
		t.Errorf("sfm_build_info missing:\n%s", out)
	}
}

func TestHTTPMiddlewareLabelsByRoutePattern(t *testing.T) {
	reg := metrics.New()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/items/{id}", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusAccepted) })
	h := reg.HTTPMiddleware()(mux)

	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/v1/items/42", nil))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/v1/items/43", nil))

	out := scrape(t, reg)
	if !strings.Contains(out, `sfm_http_requests_total{method="GET",route="/v1/items/{id}",status="202"} 2`) {
		t.Errorf("counter by route pattern missing:\n%s", out)
	}
	if !strings.Contains(out, `sfm_http_request_duration_seconds_count{method="GET",route="/v1/items/{id}"} 2`) {
		t.Errorf("duration histogram missing:\n%s", out)
	}
}

func TestUnmatchedRequestsShareOneLabel(t *testing.T) {
	reg := metrics.New()
	h := reg.HTTPMiddleware()(http.NewServeMux())
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/a1", nil))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/a2", nil))

	out := scrape(t, reg)
	if !strings.Contains(out, `sfm_http_requests_total{method="GET",route="unmatched",status="404"} 2`) {
		t.Errorf("unmatched requests must share one series:\n%s", out)
	}
	if strings.Contains(out, "/a1") {
		t.Errorf("raw path leaked into a label:\n%s", out)
	}
}

func TestHTTPMiddlewareWriterSupportsFlush(t *testing.T) {
	h := metrics.New().HTTPMiddleware()(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Errorf("Flush through the wrapper: %v", err)
		}
	}))
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/stream", nil))
}

func TestRegistererExposesCustomCollectors(t *testing.T) {
	reg := metrics.New()
	c := prometheus.NewCounter(prometheus.CounterOpts{Name: "sfm_test_events_total", Help: "test"})
	reg.Registerer().MustRegister(c)
	c.Inc()
	if out := scrape(t, reg); !strings.Contains(out, "sfm_test_events_total 1") {
		t.Errorf("custom collector missing:\n%s", out)
	}
}

// Any token is a valid HTTP method, so the raw method must never become a label value:
// an unauthenticated client could otherwise create series without bound.
func TestUnknownMethodsShareOneLabel(t *testing.T) {
	reg := metrics.New()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /known", func(http.ResponseWriter, *http.Request) {})
	h := reg.HTTPMiddleware()(mux)
	for _, method := range []string{"FROBNICATE", strings.Repeat("M", 4096)} {
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(method, "/elsewhere", nil))
	}
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/known", nil))

	out := scrape(t, reg)
	if !strings.Contains(out, `sfm_http_requests_total{method="other",route="unmatched",status="404"} 2`) {
		t.Errorf("unknown methods must share the label \"other\":\n%s", out)
	}
	if strings.Contains(out, "FROBNICATE") || strings.Contains(out, "MMMM") {
		t.Errorf("a raw method leaked into a label:\n%s", out)
	}
	if !strings.Contains(out, `sfm_http_requests_total{method="GET",route="/known",status="200"} 1`) {
		t.Errorf("a matched route keeps its method:\n%s", out)
	}
}
