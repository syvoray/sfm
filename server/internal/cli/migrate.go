// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package cli

import (
	"context"
	"io"

	"github.com/syvoray/sfm/server/internal/store"
)

func migrate(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	if len(args) != 1 || (args[0] != "up" && args[0] != "status") {
		say(stderr, "sfm: usage: sfm migrate up|status\n")
		return 2
	}
	cfg, ok := loadConfig(getenv, stderr)
	if !ok {
		return 2
	}

	if args[0] == "up" {
		n, err := store.Migrate(ctx, cfg.DatabaseURL)
		if err != nil {
			sayf(stderr, "sfm: %v\n", err)
			return 1
		}
		sayf(stdout, "applied %d migration(s)\n", n)
		return 0
	}

	states, err := store.Status(ctx, cfg.DatabaseURL)
	if err != nil {
		sayf(stderr, "sfm: %v\n", err)
		return 1
	}
	for _, s := range states {
		state := "pending"
		if s.Applied {
			state = "applied"
		}
		sayf(stdout, "%d\t%s\t%s\n", s.Version, s.Name, state)
	}
	return 0
}
