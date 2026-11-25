// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package cli

import (
	"context"
	"errors"
	"flag"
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

const serveUsage = "Usage: sfm serve [--with-worker]\n"

func serve(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Usage = func() { say(stderr, serveUsage) }
	withWorker := flags.Bool("with-worker", false, "also run the background jobs in this process")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() > 0 {
		sayf(stderr, "sfm: unexpected argument %q\n\n%s", flags.Arg(0), serveUsage)
		return 2
	}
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
	id, err := st.EnsureInstanceID(ctx)
	if err != nil {
		return fail("instance identity unavailable", err)
	}
	app, err := newApp(cfg, st, log)
	if err != nil {
		return fail("cannot start", err)
	}
	// Uploads enqueue probes, and the thumbnail and admin queue routes need the queue and the
	// thumbnail store, with or without --with-worker.
	bg := newBackground(app, log)
	if *withWorker {
		bg.work(app)
	}
	// The background work stops, and lets go of the store, before the deferred st.Close runs.
	runCtx, stopRun := context.WithCancel(ctx)
	runDone := make(chan struct{})
	go func() {
		app.run(runCtx)
		close(runDone)
	}()
	defer func() {
		stopRun()
		<-runDone
		app.uploads.Close() // finishes still running after their requests; their uploads stay pending
	}()
	app.bootstrapAI(ctx, getenv)
	defer app.closeIndex()
	if *withWorker {
		// After the AI bootstrap, so that the first index target gets the bound embedding model.
		if err := app.index.manager.Start(ctx, bg.queue); err != nil {
			return fail("the search index cannot start", err)
		}
	}

	reg := metrics.New()
	ln, err := net.Listen("tcp", cfg.HTTPAddr)
	if err != nil {
		return fail("cannot listen", err)
	}
	var metricsLn net.Listener
	if cfg.MetricsAddr != "" {
		if metricsLn, err = net.Listen("tcp", cfg.MetricsAddr); err != nil {
			_ = ln.Close()
			return fail("cannot listen for metrics", err)
		}
		log.Info("metrics listening", slog.String("addr", metricsLn.Addr().String()))
	}
	log.Info("listening", slog.String("addr", ln.Addr().String()))

	d := app.deps(log, id, reg)
	d.Queue, d.Thumbs = bg.queue, bg.thumbs
	d.Artifacts, d.Analyses, d.Notes, d.Ingest = bg.arts, bg.analyses, bg.notes, bg.ingest
	// The two stats collectors read the whole database: only serve registers them.
	reg.Registerer().MustRegister(bg.queue.Collector(), bg.queue.StatsCollector(), bg.runs.Collector())
	srv := &http.Server{
		Handler:           httpapi.NewHandler(d),
		ReadHeaderTimeout: 10 * time.Second,
	}
	// Event streams never end on their own: shutting down ends them, so that a stop with apps
	// connected is graceful instead of waiting out SFM_SHUTDOWN_TIMEOUT.
	srv.RegisterOnShutdown(app.hub.Shutdown)
	// With --with-worker the queue runs next to the servers and stops with them.
	queueCtx, stopQueue := context.WithCancel(ctx)
	defer stopQueue()
	queueDone := make(chan error, 1)
	if *withWorker {
		go func() { queueDone <- bg.queue.Run(queueCtx) }()
	} else {
		queueDone <- nil
	}
	serveErr := runServers(ctx, cfg.ShutdownTimeout, srv, ln, metricsServer(reg), metricsLn)
	stopQueue()
	if err := errors.Join(serveErr, <-queueDone); err != nil {
		return fail("server stopped with an error", err)
	}
	log.Info("stopped")
	return 0
}

// metricsServer answers only GET /metrics. The API listener never exposes it.
func metricsServer(reg *metrics.Registry) *http.Server {
	mux := http.NewServeMux()
	mux.Handle("GET /metrics", reg.Handler())
	return &http.Server{Handler: mux, ReadHeaderTimeout: 10 * time.Second}
}

// runServers runs the API server and, when metricsLn is not nil, the metrics server, until ctx
// is cancelled or either one stops; then it shuts both down.
func runServers(ctx context.Context, shutdownTimeout time.Duration, api *http.Server, apiLn net.Listener,
	metricsSrv *http.Server, metricsLn net.Listener) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()

	var wg sync.WaitGroup
	var metricsErr error
	if metricsLn != nil {
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer cancel()
			metricsErr = runHTTP(ctx, metricsSrv, metricsLn, shutdownTimeout)
		}()
	}
	apiErr := runHTTP(ctx, api, apiLn, shutdownTimeout)
	cancel()
	wg.Wait()
	return errors.Join(apiErr, metricsErr)
}

// runHTTP serves srv until ctx is cancelled, then shuts it down gracefully within shutdownTimeout.
// It returns nil on a clean shutdown.
func runHTTP(ctx context.Context, srv *http.Server, ln net.Listener, shutdownTimeout time.Duration) error {
	served := make(chan error, 1)
	go func() { served <- srv.Serve(ln) }()

	select {
	case err := <-served:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return err
	}
	if err := <-served; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
