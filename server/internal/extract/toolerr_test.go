// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package extract

import (
	"errors"
	"strings"
	"testing"

	"github.com/syvoray/sfm/server/internal/toolrun"
)

func TestToolErrKeepsAFullDiskRetryable(t *testing.T) {
	full := &toolrun.ExitError{Program: "ffmpeg", Code: 1, Stderr: "[out#0/wav @ 0x1] Error writing trailer: No space left on device\n"}
	var ee *toolrun.ExitError
	if err := toolErr(full); errors.Is(err, ErrUnparseable) || !errors.As(err, &ee) {
		t.Errorf("full disk: %v, want the exit error as it is", err)
	}
	bad := &toolrun.ExitError{Program: "ffmpeg", Code: 1, Stderr: "x.mp3: Invalid data found when processing input\n"}
	if err := toolErr(bad); !errors.Is(err, ErrUnparseable) || !strings.Contains(err.Error(), "Invalid data found") {
		t.Errorf("unreadable input: %v, want ErrUnparseable with the last stderr line", err)
	}
}
