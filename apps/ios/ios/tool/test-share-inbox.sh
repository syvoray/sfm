#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Compiles Shared/ShareInbox.swift with its command-line tests and runs them (macOS, swiftc).
set -euo pipefail

ios="$(cd "$(dirname "$0")/.." && pwd)"
out="$(mktemp -d)"
trap 'rm -rf "$out"' EXIT
swiftc "$ios/Shared/ShareInbox.swift" "$ios/Shared/Tests/main.swift" -o "$out/share-inbox-tests"
"$out/share-inbox-tests"
