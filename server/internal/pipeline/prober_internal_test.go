// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package pipeline

import (
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/toolrun"
)

func TestProbeDeadlineLeavesRoomForTheTools(t *testing.T) {
	for _, c := range []struct {
		tool, want time.Duration
	}{
		{0, 10 * time.Minute}, {2 * time.Minute, 10 * time.Minute}, {5 * time.Minute, 20 * time.Minute},
	} {
		if got := probeDeadline(toolrun.Options{Timeout: c.tool}); got != c.want {
			t.Errorf("tool timeout %v: deadline %v, want %v", c.tool, got, c.want)
		}
	}
}
