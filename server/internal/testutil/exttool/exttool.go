// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package exttool guards tests that run external programs (ffmpeg, poppler).
package exttool

import (
	"os"
	"os/exec"
	"strings"
	"testing"
)

// Require skips the test when any of the named programs is missing from PATH, or fails it
// when SFM_TEST_REQUIRE_TOOLS=1.
func Require(t testing.TB, programs ...string) {
	t.Helper()
	var missing []string
	for _, p := range programs {
		if _, err := exec.LookPath(p); err != nil {
			missing = append(missing, p)
		}
	}
	if len(missing) == 0 {
		return
	}
	list := strings.Join(missing, ", ")
	if os.Getenv("SFM_TEST_REQUIRE_TOOLS") == "1" {
		t.Fatalf("missing external programs: %s (required because SFM_TEST_REQUIRE_TOOLS=1)", list)
		return
	}
	t.Skipf("missing external programs: %s (install them, or set SFM_TEST_REQUIRE_TOOLS=1 to make this a failure)", list)
}
