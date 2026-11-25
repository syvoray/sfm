// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package index keeps the Qdrant index of the files. It is the only writer of Qdrant: every point
// is a function of PostgreSQL, so the index can always be rebuilt from it.
package index

import (
	"fmt"
	"log/slog"

	"github.com/qdrant/go-client/qdrant"
	"google.golang.org/grpc"

	"github.com/syvoray/sfm/server/internal/config"
)

// MaxReceiveBytes is the largest answer the client accepts from Qdrant. gRPC's default, 4 MiB,
// is less than one search's candidates with long card texts, or a few hundred vectors of 4096
// dimensions.
const MaxReceiveBytes = 64 << 20

// Dial builds the Qdrant client from the configuration without contacting the server, so a
// Qdrant that is down never stops a process from starting. Calls fail later with
// codes.Unavailable. The API key goes only into the request metadata.
func Dial(cfg config.Config, logger *slog.Logger) (*qdrant.Client, error) {
	c, err := qdrant.NewClient(&qdrant.Config{
		Host: cfg.QdrantHost, Port: cfg.QdrantPort, APIKey: string(cfg.QdrantAPIKey), UseTLS: cfg.QdrantTLS,
		SkipCompatibilityCheck: true, Logger: logger,
		GrpcOptions: []grpc.DialOption{grpc.WithDefaultCallOptions(grpc.MaxCallRecvMsgSize(MaxReceiveBytes))},
	})
	if err != nil {
		return nil, fmt.Errorf("index: the Qdrant client: %w", err)
	}
	return c, nil
}
