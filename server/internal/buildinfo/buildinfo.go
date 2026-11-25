// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package buildinfo identifies the running build.
package buildinfo

// Set at build time with -ldflags "-X .../buildinfo.Version=... -X .../buildinfo.Commit=...".
var (
	Version = "dev"
	Commit  = "unknown"
)

const (
	Name             = "Syvoray File Master"
	APIVersion       = "v1"
	MinClientVersion = "0.1.0"
)
