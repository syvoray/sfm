// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package cli is the sfm command line.
package cli

import (
	"context"
	"fmt"
	"io"

	"github.com/syvoray/sfm/server/internal/buildinfo"
	"github.com/syvoray/sfm/server/internal/config"
)

const usage = `Usage: sfm <command>

Commands:
  serve                  run the API server
  serve --with-worker    also run background jobs in the API process
  worker                 run background jobs (probe, import, scheduled housekeeping)
  migrate up             apply the pending database migrations
  migrate status         list the migrations and whether each is applied
  healthcheck            exit 0 when the local server answers /healthz
  healthcheck --metrics  check /healthz on SFM_METRICS_ADDR (the worker)
  admin user create      create a user (password on standard input)
  admin import <dir> --user <email> [--into <folder>] [--detach] [--dry-run]
                         import a directory the workers can read into a user's files
  fakeai [--addr :9099]   serve the deterministic fake AI provider (development and tests)
  version                print the version
  help                   show this help

Configuration comes from SFM_* environment variables.
`

// Run executes the sfm command line and returns the process exit code:
// 0 success, 1 runtime failure, 2 usage or configuration error.
// Logs go to stdout; usage and errors go to stderr prefixed with "sfm: ".
func Run(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		say(stderr, usage)
		return 2
	}
	switch args[0] {
	case "-h", "--help", "help":
		say(stdout, usage)
		return 0
	case "version":
		sayf(stdout, "sfm %s (%s)\n", buildinfo.Version, buildinfo.Commit)
		return 0
	case "serve":
		return serve(ctx, args[1:], getenv, stdout, stderr)
	case "worker":
		if len(args) > 1 {
			sayf(stderr, "sfm: unexpected argument %q\n\n%s", args[1], usage)
			return 2
		}
		return worker(ctx, getenv, stdout, stderr)
	case "migrate":
		return migrate(ctx, args[1:], getenv, stdout, stderr)
	case "healthcheck":
		return healthcheck(ctx, args[1:], getenv, stderr)
	case "admin":
		return runAdmin(ctx, args[1:], getenv, stdout, stderr)
	case "fakeai":
		return runFakeAI(ctx, args[1:], stdout, stderr)
	default:
		sayf(stderr, "sfm: unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}

// loadConfig reports a configuration error on stderr; ok is false when there is one.
func loadConfig(getenv func(string) string, stderr io.Writer) (cfg config.Config, ok bool) {
	cfg, err := config.Load(getenv)
	if err != nil {
		sayf(stderr, "sfm: %v\n", err)
		return config.Config{}, false
	}
	return cfg, true
}

// say and sayf write to the terminal streams. A failed write to stdout or stderr has nowhere
// left to be reported, so its error is dropped on purpose.
func say(w io.Writer, text string) { _, _ = io.WriteString(w, text) }

func sayf(w io.Writer, format string, args ...any) { _, _ = fmt.Fprintf(w, format, args...) }
