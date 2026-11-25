// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package store

import (
	"strings"
	"testing"
)

func TestScrubHidesEveryPasswordForm(t *testing.T) {
	cases := []string{
		"postgres://sfm:hunter2@db/sfm",
		"postgres://sfm@db/sfm?password=hunter2",
		"postgres://sfm@db/sfm?sslpassword=hunter2&sslmode=require",
	}
	for _, url := range cases {
		if got := scrub("dial failed for "+url+" with hunter2", url); strings.Contains(got, "hunter2") {
			t.Errorf("scrub with %q left the password: %q", url, got)
		}
	}
}
