// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package cli

import (
	"context"
	"errors"
	"flag"
	"io"
	"log/slog"
	"time"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/config"
	"github.com/syvoray/sfm/server/internal/importer"
	"github.com/syvoray/sfm/server/internal/store"
)

const importUsage = "Usage: sfm admin import <dir> --user <email> [--into <folder>] [--detach] [--dry-run]\n"

// How admin import follows an import it started.
const (
	importPoll        = time.Second
	importProgress    = 5 * time.Second  // at most one progress line this often
	importNoWorker    = 30 * time.Second // still queued after this: say that a worker is needed
	importNoWorkerMsg = "waiting for a worker to pick up the import (is \"sfm worker\" or \"sfm serve --with-worker\" running?)\n"
)

// adminImport is "sfm admin import <dir> --user <email> [--into <folder>] [--detach] [--dry-run]".
// The directory may come before, between or after the options. It first prints what the source
// holds; --dry-run stops there, having written nothing.
func adminImport(ctx context.Context, args []string, getenv func(string) string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("admin import", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fs.Usage = func() { say(stderr, importUsage) }
	user := fs.String("user", "", "e-mail address of the user whose files receive the import")
	into := fs.String("into", "", "folder of the user's personal space; missing folders are created")
	detach := fs.Bool("detach", false, "return once the import is queued")
	dryRun := fs.Bool("dry-run", false, "print what the import would bring in, and record nothing")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	var dir string
	if rest := fs.Args(); len(rest) > 0 {
		dir = rest[0]
		if err := fs.Parse(rest[1:]); err != nil {
			return 2
		}
		if fs.NArg() > 0 {
			say(stderr, importUsage)
			return 2
		}
	}
	if dir == "" || *user == "" {
		say(stderr, importUsage)
		return 2
	}
	var cfg config.Config
	if !*dryRun {
		var ok bool
		if cfg, ok = loadConfig(getenv, stderr); !ok {
			return 2
		}
	}
	summary, err := importer.Survey(ctx, dir)
	if err != nil {
		return reportError(stderr, err)
	}
	sayf(stdout, "%s\n", summary)
	if *dryRun {
		return 0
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
	log := slog.New(slog.DiscardHandler)
	a, err := newApp(cfg, st, log)
	if err != nil {
		sayf(stderr, "sfm: %v\n", err)
		return 1
	}
	// No hub and no queue run here: this process only enqueues.
	b := newBackground(a, log)
	defer a.closeIndex()
	id, err := b.importer.Start(ctx, importer.Request{SourceDir: dir, UserEmail: *user, Into: *into})
	if err != nil {
		return reportError(stderr, err)
	}
	s, err := b.importer.Status(ctx, id)
	if err != nil {
		sayf(stderr, "sfm: %v\n", err)
		return 1
	}
	sayf(stdout, "import %s queued: %s -> %s\n", id, s.SourceDir, s.DestPath)
	if *detach {
		return 0
	}
	return followImport(ctx, b.importer, s, stdout, stderr)
}

// followImport prints the progress of an import until it ends or ctx does.
func followImport(ctx context.Context, im *importer.Importer, s importer.Status, stdout, stderr io.Writer) int {
	started := time.Now()
	var printedAt time.Time
	printed := s
	warned := false
	t := time.NewTicker(importPoll)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			sayf(stdout, "stopped waiting; import %s continues in the background\n", s.ID)
			return 0
		case <-t.C:
		}
		next, err := im.Status(ctx, s.ID)
		if err != nil {
			if ctx.Err() != nil {
				continue // reported by the select
			}
			sayf(stderr, "sfm: %v\n", err)
			return 1
		}
		s = next
		switch s.State {
		case "done":
			sayf(stdout, "import %s done: %d imported, %d skipped, %d ignored, %d failed (%d bytes)\n",
				s.ID, s.Imported, s.Skipped, s.Ignored, s.Failed, s.Bytes)
			if s.Failed > 0 {
				sayf(stderr, "sfm: %d file(s) could not be imported; last error: %s\n", s.Failed, s.LastError)
				return 1
			}
			return 0
		case "failed":
			sayf(stderr, "sfm: import %s failed: %s\n", s.ID, s.LastError)
			return 1
		case "queued":
			if !warned && time.Since(started) >= importNoWorker {
				say(stderr, importNoWorkerMsg)
				warned = true
			}
		}
		if counts(s) != counts(printed) && time.Since(printedAt) >= importProgress {
			sayf(stdout, "importing: %d imported, %d skipped, %d ignored, %d failed\n", s.Imported, s.Skipped, s.Ignored, s.Failed)
			printed, printedAt = s, time.Now()
		}
	}
}

func counts(s importer.Status) [4]int64 { return [4]int64{s.Imported, s.Skipped, s.Ignored, s.Failed} }

// reportError prints an error of the services as "sfm: <code>: <detail>", like admin user create.
func reportError(stderr io.Writer, err error) int {
	var ae *apperr.Error
	if errors.As(err, &ae) {
		code := ae.Code
		if code == "" {
			code = string(ae.Kind)
		}
		sayf(stderr, "sfm: %s: %s\n", code, ae.Detail)
		return 1
	}
	sayf(stderr, "sfm: %v\n", err)
	return 1
}
