// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package httpapi

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/syvoray/sfm/server/internal/httpapi/gen"
)

// NewWorkerListener is what sfm worker serves on SFM_METRICS_ADDR (contract §3.5): GET /metrics
// from metrics, and GET /healthz, which answers {"status":"ok"} while health returns nil and a 503
// not_ready problem otherwise (the error itself goes only to the log). Anything else is a 404 problem.
func NewWorkerListener(log *slog.Logger, metrics http.Handler, health func() error) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", metrics)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := health(); err != nil {
			log.Warn("worker not healthy", slog.String("error", err.Error()))
			WriteProblem(w, r, http.StatusServiceUnavailable, CodeNotReady, "the job queue is not working")
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(gen.Health{Status: "ok"})
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		WriteProblem(w, r, http.StatusNotFound, CodeNotFound, "")
	})
	return mux
}
