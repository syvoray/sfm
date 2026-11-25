// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package cli

import (
	"context"
	"errors"
	"flag"
	"io"

	"github.com/syvoray/sfm/server/internal/fakeai"
)

// runFakeAI serves the deterministic fake AI provider until ctx ends. It needs no configuration.
func runFakeAI(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("fakeai", flag.ContinueOnError)
	fs.SetOutput(stderr)
	addr := fs.String("addr", ":9099", "address to listen on")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if fs.NArg() > 0 {
		sayf(stderr, "sfm: unexpected argument %q\n", fs.Arg(0))
		return 2
	}
	s, err := fakeai.Listen(*addr)
	if err != nil {
		sayf(stderr, "sfm: fakeai: %v\n", err)
		return 1
	}
	sayf(stdout, "fakeai listening on %s\n", s.Addr())
	<-ctx.Done()
	s.Close()
	return 0
}
