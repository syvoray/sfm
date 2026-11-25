// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package cli

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/syvoray/sfm/server/internal/httpapi"
	"github.com/syvoray/sfm/server/internal/logging"
	"github.com/syvoray/sfm/server/internal/metrics"
	"github.com/syvoray/sfm/server/internal/store"
)

// worker runs the background jobs until ctx ends. It never listens on SFM_HTTP_ADDR; with
// SFM_METRICS_ADDR it serves /metrics and /healthz there.
func worker(ctx context.Context, getenv func(string) string, stdout, stderr io.Writer) int {
	cfg, ok := loadConfig(getenv, stderr)
	if !ok {
		return 2
	}
	log := logging.New(stdout, cfg.LogLevel, cfg.LogFormat)
	fail := func(msg string, err error) int {
		log.Error(msg, slog.String("error", err.Error()))
		sayf(stderr, "sfm: %s: %v\n", msg, err)
		return 1
	}
	st, err := store.Open(ctx, cfg.DatabaseURL, cfg.DBConnectTimeout)
	if err != nil {
		return fail("database unavailable", err)
	}
	defer st.Close()
	log.Info("database connected", slog.String("url", cfg.RedactedDatabaseURL()))
	if cfg.AutoMigrate {
		n, err := store.Migrate(ctx, cfg.DatabaseURL)
		if err != nil {
			return fail("migrations failed", err)
		}
		log.Info("migrations applied", slog.Int("count", n))
	}
	a, err := newApp(cfg, st, log)
	if err != nil {
		return fail("cannot start", err)
	}
	b := newBackground(a, log)
	b.work(a)
	reg := metrics.New()
	reg.Registerer().MustRegister(b.queue.Collector())
	reg.Registerer().MustRegister(a.ai.Collectors()...)

	var metricsLn net.Listener
	if cfg.MetricsAddr != "" {
		if metricsLn, err = net.Listen("tcp", cfg.MetricsAddr); err != nil {
			return fail("cannot listen for metrics", err)
		}
		log.Info("metrics listening", slog.String("addr", metricsLn.Addr().String()))
	}

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		a.run(ctx) // the event hub: the worker publishes pipeline.progress
	}()
	var listenErr error
	if metricsLn != nil {
		srv := &http.Server{
			Handler:           httpapi.NewWorkerListener(log, reg.Handler(), b.queue.Health),
			ReadHeaderTimeout: 10 * time.Second,
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer cancel()
			listenErr = runHTTP(ctx, srv, metricsLn, cfg.ShutdownTimeout)
		}()
	}
	a.bootstrapAI(ctx, getenv)
	defer a.closeIndex()
	// After the AI bootstrap, so that the first index target gets the bound embedding model.
	if err := a.index.manager.Start(ctx, b.queue); err != nil {
		cancel()
		wg.Wait()
		return fail("the search index cannot start", err)
	}
	log.Info("worker started")
	queueErr := b.queue.Run(ctx)
	cancel()
	wg.Wait()
	a.uploads.Close()
	if err := errors.Join(queueErr, listenErr); err != nil {
		return fail("worker stopped with an error", err)
	}
	log.Info("stopped")
	return 0
}
