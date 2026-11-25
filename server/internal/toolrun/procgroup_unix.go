// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

//go:build unix

package toolrun

import (
	"os/exec"
	"syscall"
)

// ownProcessGroup starts the program in a process group of its own and makes cancellation kill
// the whole group: a child the program started (ffmpeg's helpers, a shell's background job)
// would otherwise keep running and hold the output pipe open.
func ownProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
}
