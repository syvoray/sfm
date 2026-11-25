// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestWorkerListener(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	metrics := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, "sfm_up 1\n") })
	var healthErr error
	h := NewWorkerListener(log, metrics, func() error { return healthErr })
	serve := func(path string) (*http.Request, *httptest.ResponseRecorder) {
		req := httptest.NewRequest("GET", path, nil)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return req, rec
	}
	req, rec := serve("/healthz")
	if rec.Code != 200 || strings.TrimSpace(rec.Body.String()) != `{"status":"ok"}` {
		t.Errorf("/healthz: %d %s", rec.Code, rec.Body)
	}
	assertRawMatchesContract(t, req, rec)
	if _, rec := serve("/metrics"); rec.Code != 200 || rec.Body.String() != "sfm_up 1\n" {
		t.Errorf("/metrics: %d %q", rec.Code, rec.Body)
	}
	healthErr = errors.New("jobs: no heartbeat for 75s: dial tcp 10.0.0.5:5432: connection refused")
	req, rec = serve("/healthz")
	if rec.Code != http.StatusServiceUnavailable || problemCode(t, rec) != "not_ready" || strings.Contains(rec.Body.String(), "10.0.0.5") {
		t.Errorf("/healthz of a stuck worker: %d %s", rec.Code, rec.Body)
	}
	assertRawMatchesContract(t, req, rec)
	for _, path := range []string{"/readyz", "/v1/server-info"} {
		if _, rec := serve(path); rec.Code != http.StatusNotFound || problemCode(t, rec) != "not_found" {
			t.Errorf("%s on the worker listener: %d %s", path, rec.Code, rec.Body)
		}
	}
}
