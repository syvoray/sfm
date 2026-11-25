// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

//go:build !unix

package toolrun

import "os/exec"

// ownProcessGroup kills only the program itself where process groups do not exist.
func ownProcessGroup(cmd *exec.Cmd) {
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return nil
		}
		return cmd.Process.Kill()
	}
}
