// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package index_test

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/qdrant/go-client/qdrant"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"github.com/syvoray/sfm/server/internal/config"
	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/testutil/qdranttest"
)

func qdrantConfig(t *testing.T, addr string) config.Config {
	t.Helper()
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := strconv.Atoi(port)
	return config.Config{QdrantHost: host, QdrantPort: p}
}

func TestDialDoesNotContactTheServer(t *testing.T) {
	start := time.Now()
	c, err := index.Dial(qdrantConfig(t, "127.0.0.1:1"), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil || c == nil {
		t.Fatalf("Dial = %v, %v", c, err)
	}
	defer func() { _ = c.Close() }()
	if d := time.Since(start); d > time.Second {
		t.Errorf("Dial took %v; it must not wait for the server", d)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if _, err := c.HealthCheck(ctx); status.Code(err) != codes.Unavailable {
		t.Errorf("HealthCheck on a closed port: %v, want codes.Unavailable", err)
	}
}

func TestDialReachesQdrant(t *testing.T) {
	c, err := index.Dial(qdrantConfig(t, qdranttest.Addr(t)), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	hc, err := c.HealthCheck(context.Background())
	if err != nil || hc.GetVersion() != "1.19.2" {
		t.Errorf("HealthCheck = %v, %v", hc, err)
	}
}

func TestDialNeverLogsTheAPIKey(t *testing.T) {
	var logs bytes.Buffer
	cfg := qdrantConfig(t, "127.0.0.1:1")
	cfg.QdrantAPIKey = "k3y-must-not-leak"
	c, err := index.Dial(cfg, slog.New(slog.NewJSONHandler(&logs, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err = c.HealthCheck(ctx)
	if strings.Contains(logs.String()+fmt.Sprint(err), "k3y-must-not-leak") {
		t.Errorf("the API key leaked:\n%s\n%v", logs.String(), err)
	}
	if !strings.Contains(logs.String(), "without TLS") {
		t.Errorf("a key over plaintext must be warned about:\n%s", logs.String())
	}
}

// Reading many long vectors at once (300 at 4096 dimensions, about 5 MB) passes gRPC's default
// 4 MiB receive limit: Dial raises it.
func TestDialReceivesAnswersOverFourMiB(t *testing.T) {
	ctx := context.Background()
	c, err := index.Dial(qdrantConfig(t, qdranttest.Addr(t)), slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = c.Close() }()
	name := "dial_large_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := c.CreateCollection(ctx, &qdrant.CreateCollection{CollectionName: name,
		VectorsConfig: qdrant.NewVectorsConfigMap(map[string]*qdrant.VectorParams{
			index.VectorDense: {Size: 4096, Distance: qdrant.Distance_Cosine},
		})}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.DeleteCollection(context.Background(), name) })
	vector := make([]float32, 4096)
	for i := range vector {
		vector[i] = float32(i%7) + 1
	}
	points := make([]index.Point, 300)
	ids := make([]*qdrant.PointId, len(points))
	for i := range points {
		points[i] = index.Point{ID: uuid.New(), Dense: vector, Payload: map[string]any{}}
		ids[i] = qdrant.NewID(points[i].ID.String())
	}
	if err := index.NewWriter(c).Upsert(ctx, name, index.VectorDense, points); err != nil {
		t.Fatal(err)
	}
	got, err := c.Get(ctx, &qdrant.GetPoints{CollectionName: name, Ids: ids, WithVectors: qdrant.NewWithVectors(true)})
	if err != nil || len(got) != len(points) {
		t.Fatalf("one Get of %d long vectors: %d points, %v", len(points), len(got), err)
	}
}
