#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Compiles the Flutter-free native files of the macOS Runner with their command-line tests and
# runs them (macOS, swiftc).
set -euo pipefail

macos="$(cd "$(dirname "$0")/.." && pwd)"
out="$(mktemp -d)"
trap 'rm -rf "$out"' EXIT
swiftc "$macos/Runner/SystemAccess.swift" "$macos/Runner/DropWindow.swift" \
  "$macos/Runner/AppMenu.swift" "$macos/RunnerNativeTests/main.swift" -o "$out/native-tests"
"$out/native-tests"
