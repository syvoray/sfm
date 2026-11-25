// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Command gensamples writes the sample documents of samples.WriteAll into a directory, for the
// start-up checks of the ingestion plan: go run ./internal/testutil/samples/cmd/gensamples <dir>.
package main

import (
	"fmt"
	"os"

	"github.com/syvoray/sfm/server/internal/testutil/samples"
)

func main() {
	if len(os.Args) != 2 {
		fmt.Fprintln(os.Stderr, "usage: gensamples <dir>")
		os.Exit(1)
	}
	if err := samples.WriteAll(os.Args[1]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
