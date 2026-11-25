// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package metrics exposes the server's Prometheus metrics.
package metrics

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promhttp"

	"github.com/syvoray/sfm/server/internal/buildinfo"
)

// Registry holds the server's collectors.
type Registry struct {
	reg      *prometheus.Registry
	requests *prometheus.CounterVec
	duration *prometheus.HistogramVec
}

// New registers the Go and process collectors and the gauge sfm_build_info{version,commit} = 1.
func New() *Registry {
	reg := prometheus.NewRegistry()
	build := prometheus.NewGauge(prometheus.GaugeOpts{
		Name:        "sfm_build_info",
		Help:        "Always 1; the labels identify the running build.",
		ConstLabels: prometheus.Labels{"version": buildinfo.Version, "commit": buildinfo.Commit},
	})
	build.Set(1)
	requests := prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "sfm_http_requests_total",
		Help: "HTTP requests served, by method, route pattern and status.",
	}, []string{"method", "route", "status"})
	duration := prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "sfm_http_request_duration_seconds",
		Help:    "HTTP request duration, by method and route pattern.",
		Buckets: prometheus.DefBuckets,
	}, []string{"method", "route"})
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
		build, requests, duration,
	)
	return &Registry{reg: reg, requests: requests, duration: duration}
}

// Handler serves this registry in the Prometheus text format.
func (r *Registry) Handler() http.Handler {
	return promhttp.HandlerFor(r.reg, promhttp.HandlerOpts{Registry: r.reg})
}

// Registerer is where other packages register their own collectors.
func (r *Registry) Registerer() prometheus.Registerer { return r.reg }

// HTTPMiddleware records:
//
//	sfm_http_requests_total{method,route,status}        counter (method: see methodOf)
//	sfm_http_request_duration_seconds{method,route}     histogram, default buckets
//
// route is r.Pattern without the method prefix (e.g. "/v1/server-info"), read after the next
// handler returns, or "unmatched" when the mux matched nothing. Never the raw path.
// Its ResponseWriter wrapper implements Unwrap() so http.ResponseController (Flush, write
// deadlines) keeps working; server-sent events depend on it.
func (r *Registry) HTTPMiddleware() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			start := time.Now()
			sw := &statusWriter{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(sw, req)
			route := routeOf(req.Pattern)
			method := methodOf(req)
			r.requests.WithLabelValues(method, route, strconv.Itoa(sw.status)).Inc()
			r.duration.WithLabelValues(method, route).Observe(time.Since(start).Seconds())
		})
	}
}

// knownMethods are the HTTP methods that may appear as a label value.
var knownMethods = map[string]bool{
	http.MethodGet: true, http.MethodHead: true, http.MethodPost: true, http.MethodPut: true,
	http.MethodPatch: true, http.MethodDelete: true, http.MethodOptions: true,
	http.MethodConnect: true, http.MethodTrace: true,
}

// methodOf is the method of the matched pattern, or the request's method when it is a known
// one, or "other". Any token is a valid HTTP method, so the raw value never becomes a label.
func methodOf(req *http.Request) string {
	if i := strings.IndexByte(req.Pattern, ' '); i > 0 {
		return req.Pattern[:i]
	}
	if knownMethods[req.Method] {
		return req.Method
	}
	return "other"
}

// routeOf turns a ServeMux pattern such as "GET /v1/items/{id}" into "/v1/items/{id}".
func routeOf(pattern string) string {
	if pattern == "" {
		return "unmatched"
	}
	if i := strings.IndexByte(pattern, ' '); i >= 0 {
		return pattern[i+1:]
	}
	return pattern
}

type statusWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (s *statusWriter) WriteHeader(code int) {
	if !s.wroteHeader {
		s.status = code
		s.wroteHeader = true
	}
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusWriter) Write(b []byte) (int, error) {
	if !s.wroteHeader {
		s.status = http.StatusOK
		s.wroteHeader = true
	}
	return s.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the underlying writer.
func (s *statusWriter) Unwrap() http.ResponseWriter { return s.ResponseWriter }
