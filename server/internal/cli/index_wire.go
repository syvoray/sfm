// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package cli

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/qdrant/go-client/qdrant"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/config"
	"github.com/syvoray/sfm/server/internal/events"
	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/search"
	"github.com/syvoray/sfm/server/internal/store"
)

// indexParts is the index wiring every process shares.
type indexParts struct {
	qdrant   *qdrant.Client
	manager  *index.Manager
	taxonomy search.Taxonomy // P05's *analysis.Store, set in newBackground
}

// pendingWithEmbeds extends the ingestion's backlog counter (P05) with the embedding work: for
// ai.RoleEmbed it reports what a full reindex would embed now (index.Status.Estimate), because
// binding an embedding model, first time or a new one, starts a reindex (spec §12.4). Other roles
// are answered by base; rerank stays at zero, as search reranks only interactively.
func pendingWithEmbeds(base ai.PendingWork, status func(context.Context) (index.Status, error)) ai.PendingWork {
	return func(ctx context.Context, role ai.Role) (int64, float64, error) {
		switch role {
		case ai.RoleEmbed:
			st, err := status(ctx)
			if err != nil {
				return 0, 0, err
			}
			return st.Estimate.Calls, float64(st.Estimate.Tokens), nil
		case ai.RoleRerank:
			return 0, 0, nil
		}
		return base(ctx, role)
	}
}

// newIndexParts dials Qdrant without contacting it and builds the index manager over the readers of
// P02, P04 and P05. It never fails because Qdrant is down.
func newIndexParts(cfg config.Config, log *slog.Logger, st *store.Store, src index.SourceDeps, aiSvc index.AI, hub *events.Hub) (*indexParts, error) {
	qc, err := index.Dial(cfg, log)
	if err != nil {
		return nil, err
	}
	m := index.NewManager(index.Deps{
		Store: st, Qdrant: qc, AI: aiSvc, Source: index.NewSource(src), Changes: index.Changes{}, Events: hub, Logger: log,
	}, index.Config{Prefix: cfg.QdrantPrefix, EmbedDimensions: cfg.EmbedDimensions})
	return &indexParts{qdrant: qc, manager: m}, nil
}

// searchService builds the search service and registers its metrics and the index collector on reg.
func (p *indexParts) searchService(cfg config.Config, log *slog.Logger, st *store.Store, fs search.Files, aiSvc search.AI,
	tax search.Taxonomy, reg prometheus.Registerer) (*search.Service, error) {
	m, err := search.NewMetrics(reg)
	if err != nil {
		return nil, fmt.Errorf("search metrics: %w", err)
	}
	if err := reg.Register(p.manager.Collector()); err != nil {
		return nil, fmt.Errorf("index metrics: %w", err)
	}
	return search.New(search.Deps{
		Qdrant: p.qdrant, Index: p.manager.Catalog(), AI: aiSvc, Files: fs, Queries: st.Queries(), Taxonomy: tax, Logger: log,
	}, search.Options{Strict: cfg.SearchStrict, RerankCandidates: cfg.SearchRerankCandidates, Metrics: m}), nil
}

// closeIndex closes the Qdrant client of a process that built the index parts.
func (a *app) closeIndex() {
	if a.index != nil {
		_ = a.index.qdrant.Close()
	}
}
