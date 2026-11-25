// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package cli

import (
	"context"
	"io"

	"github.com/syvoray/sfm/server/internal/index"
	"github.com/syvoray/sfm/server/internal/store"
)

// adminReindex is "sfm admin reindex": it takes no arguments, never asks for confirmation and only
// writes the request to Postgres (index.RequestReindex), so it works whatever the state of Qdrant,
// also after a backup restore into an empty Qdrant. Exit 0 on success, 2 on any argument, 1 on error.
func adminReindex(ctx context.Context, st *store.Store, args []string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		say(stderr, "sfm admin reindex takes no arguments\n")
		return 2
	}
	if err := index.RequestReindex(ctx, st.Queries(), index.ReindexOptions{}); err != nil {
		sayf(stderr, "sfm: %v\n", err)
		return 1
	}
	say(stdout, "reindex requested; a worker starts it within 10 seconds (GET /v1/admin/index shows the progress)\n")
	return 0
}

// adminReindexCommand opens the database as the other admin commands do and runs adminReindex.
func adminReindexCommand(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	if len(args) > 0 {
		say(stderr, "sfm admin reindex takes no arguments\n")
		return 2
	}
	cfg, ok := loadConfig(getenv, stderr)
	if !ok {
		return 2
	}
	st, err := store.Open(ctx, cfg.DatabaseURL, cfg.DBConnectTimeout)
	if err != nil {
		sayf(stderr, "sfm: %v\n", err)
		return 1
	}
	defer st.Close()
	if cfg.AutoMigrate {
		if _, err := store.Migrate(ctx, cfg.DatabaseURL); err != nil {
			sayf(stderr, "sfm: %v\n", err)
			return 1
		}
	}
	return adminReindex(ctx, st, args, stdout, stderr)
}
