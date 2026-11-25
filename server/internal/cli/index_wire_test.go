// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package cli

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/prometheus/client_golang/prometheus"

	"github.com/syvoray/sfm/server/internal/ai"
	"github.com/syvoray/sfm/server/internal/config"
	"github.com/syvoray/sfm/server/internal/events"
	"github.com/syvoray/sfm/server/internal/fakeai"
	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/testutil/pgtest"
)

func TestIndexPartsDoNotNeedQdrantToStart(t *testing.T) {
	ctx := context.Background()
	dsn := pgtest.NewDatabase(t)
	if _, err := store.Migrate(ctx, dsn); err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(ctx, dsn, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	svc, _ := fakeai.NewService(t, st)
	cfg := config.Config{QdrantHost: "127.0.0.1", QdrantPort: 1, QdrantPrefix: "sfm", SearchRerankCandidates: 64}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	parts, err := newIndexParts(cfg, log, st, index.SourceDeps{Queries: st.Queries()}, svc, events.NewHub(st.Pool(), log))
	if err != nil {
		t.Fatalf("newIndexParts with Qdrant down: %v", err)
	}
	defer func() { _ = parts.qdrant.Close() }()
	reg := prometheus.NewRegistry()
	if _, err := parts.searchService(cfg, log, st, nil, svc, nil, reg); err != nil {
		t.Fatal(err)
	}
	if _, err := parts.searchService(cfg, log, st, nil, svc, nil, reg); err == nil {
		t.Error("a second registration of the same metrics must fail")
	}
}

func TestPendingWorkAddsTheEmbeddingBacklog(t *testing.T) {
	base := func(_ context.Context, r ai.Role) (int64, float64, error) {
		if r == ai.RoleChat {
			return 7, 7000, nil
		}
		return 0, 0, nil
	}
	status := func(context.Context) (index.Status, error) {
		return index.Status{Estimate: index.Estimate{Points: 640, Tokens: 256000, Calls: 20}}, nil
	}
	pw := pendingWithEmbeds(base, status)
	if calls, units, err := pw(context.Background(), ai.RoleEmbed); err != nil || calls != 20 || units != 256000 {
		t.Errorf("embed = (%d, %v, %v), want the reindex estimate (20, 256000, nil)", calls, units, err)
	}
	if calls, units, _ := pw(context.Background(), ai.RoleChat); calls != 7 || units != 7000 {
		t.Errorf("chat = (%d, %v), want the ingestion's (7, 7000)", calls, units)
	}
	if calls, units, _ := pw(context.Background(), ai.RoleRerank); calls != 0 || units != 0 {
		t.Errorf("rerank = (%d, %v), want (0, 0)", calls, units)
	}
	broken := pendingWithEmbeds(base, func(context.Context) (index.Status, error) { return index.Status{}, errors.New("db down") })
	if _, _, err := broken(context.Background(), ai.RoleEmbed); err == nil {
		t.Error("an index status error must reach the estimate")
	}
}
