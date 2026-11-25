// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package cli

import (
	"context"
	"fmt"
	"log/slog"
	"path/filepath"
	"sync"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/ai/adapters"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/blob"
	"github.com/syvoray/sfm/server/internal/config"
	"github.com/syvoray/sfm/server/internal/events"
	"github.com/syvoray/sfm/server/internal/files"
	"github.com/syvoray/sfm/server/internal/httpapi"
	"github.com/syvoray/sfm/server/internal/metrics"
	"github.com/syvoray/sfm/server/internal/search"
	"github.com/syvoray/sfm/server/internal/secrets"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/upload"
)

// app is the composition root: everything serve builds from the configuration. P02 part B
// builds the worker from the same function.
type app struct {
	cfg     config.Config
	store   *store.Store
	keyring *secrets.Keyring
	tokens  *auth.Tokens
	auth    *auth.Service
	blobs   *blob.FS
	content *auth.ContentSigner
	files   *files.Service
	uploads *upload.Service
	hub     *events.Hub
	ai      *ai.Service
	log     *slog.Logger
	index   *indexParts // built by newBackground (P06)
}

// newApp wires the services.
func newApp(cfg config.Config, st *store.Store, log *slog.Logger) (*app, error) {
	keyring, err := secrets.New([]byte(cfg.SecretKey))
	if err != nil {
		return nil, fmt.Errorf("secret key: %w", err)
	}
	tokens := auth.NewTokens(keyring, cfg.AccessTokenTTL)
	blobs, err := blob.NewFS(filepath.Join(cfg.DataDir, "blobs"))
	if err != nil {
		return nil, err
	}
	content := auth.NewContentSigner(keyring, cfg.ContentURLTTL)
	a := &app{
		cfg:     cfg,
		store:   st,
		keyring: keyring,
		tokens:  tokens,
		auth:    auth.NewService(st, tokens, cfg.RefreshTokenTTL),
		blobs:   blobs,
		content: content,
		files:   files.NewService(st, blobs, content),
		hub:     events.NewHub(st.Pool(), log),
		log:     log,
	}
	a.ai, err = ai.New(ai.Config{External: cfg.AIExternal, LocalHosts: cfg.AILocalHosts, HealthInterval: cfg.AIHealthInterval},
		ai.Deps{Store: st, Keyring: keyring, Protocols: adapters.New(), Events: a.hub, Logger: log})
	if err != nil {
		return nil, err
	}
	a.auth.OnUserCreated(a.files.CreatePersonalSpaceTx)
	a.uploads, err = upload.New(upload.Config{
		Dir: filepath.Join(cfg.DataDir, "uploads"), MaxSize: cfg.MaxUploadBytes, TTL: cfg.UploadTTL,
	}, st, a.files, blobs, a.auth, log)
	if err != nil {
		return nil, err
	}
	return a, nil
}

// run keeps the event hub and the AI service's reload going until ctx ends: every process that
// publishes events runs it. The upload cleanup P02 part A ran here on a ticker is the
// uploads-cleanup task of the job queue now (background.work).
func (a *app) run(ctx context.Context) {
	var wg sync.WaitGroup
	wg.Go(func() { _ = a.ai.Run(ctx) })
	_ = a.hub.Run(ctx)
	wg.Wait()
}

// bootstrapAI applies SFM_AI_BOOTSTRAP_FILE to an empty AI configuration. A file that cannot be
// applied is logged and the process goes on; the next start tries again (docs/ai/bootstrap.md).
func (a *app) bootstrapAI(ctx context.Context, getenv func(string) string) {
	applied, err := a.ai.Bootstrap(ctx, a.cfg.AIBootstrapFile, getenv)
	switch {
	case err != nil:
		a.log.Error("ai bootstrap failed", slog.String("error", err.Error()))
	case applied:
		a.log.Info("ai bootstrap applied", slog.String("file", a.cfg.AIBootstrapFile))
	}
}

// deps returns what serve passes to httpapi.NewHandler.
func (a *app) deps(log *slog.Logger, instanceID uuid.UUID, reg *metrics.Registry) httpapi.Deps {
	if reg != nil {
		reg.Registerer().MustRegister(a.uploads.Collectors()...)
		reg.Registerer().MustRegister(a.hub.Collectors()...)
		reg.Registerer().MustRegister(a.ai.Collectors()...)
	}
	d := httpapi.Deps{
		Logger:         log,
		Ready:          a.store,
		InstanceID:     instanceID,
		Metrics:        reg,
		Auth:           a.auth,
		TrustedProxies: a.cfg.TrustedProxies.Prefixes(),
		Files:          a.files,
		Content:        a.content,
		Blobs:          a.blobs,
		Features:       []string{"files", "ai", "ingestion"}, // ai: the layer and its administration exist, bound or not
		Limits: map[string]int64{
			"max_upload_bytes":     a.cfg.MaxUploadBytes,
			"note_max_duration_ms": a.cfg.NoteMaxDuration.Milliseconds(), // where the apps stop a voice recording
		},
		Uploads: a.uploads,
		Events:  a.hub,
		AI:      a.ai,
	}
	if a.index != nil {
		registerer := prometheus.Registerer(prometheus.NewRegistry()) // a process without metrics
		if reg != nil {
			registerer = reg.Registerer()
		}
		svc, err := a.index.searchService(a.cfg, log, a.store, a.files, a.ai, a.index.taxonomy, registerer)
		if err != nil {
			panic(fmt.Sprintf("the search metrics are registered twice: %v", err)) // a programming error
		}
		d.Search, d.Index = svc, a.index.manager
		d.Features = append(d.Features, "search")
		// Ask answers from the search's passages: it is served wherever search is (P07). Whether the
		// chat role is bound and up is GET /v1/ai/status's to say.
		d.Ask = search.NewAsker(svc, a.ai, search.AskOptions{Metrics: search.NewAskMetrics(registerer)})
		d.Features = append(d.Features, "ask")
	}
	return d
}
