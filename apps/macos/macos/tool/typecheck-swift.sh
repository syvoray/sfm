#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# typecheck-swift.sh <FlutterMacOS.xcframework/macos-arm64_x86_64 dir> <macOS SDK>
#
# Type-checks the Runner's Swift without Xcode, at the project's deployment target and in Swift 5,
# the target's SWIFT_VERSION: against the FlutterMacOS.framework headers of the engine Flutter
# downloaded and the macOS SDK. RegisterGeneratedPlugins, which flutter writes at build time, is
# declared by a stub. CI compiles the app for real (flutter build macos).
set -euo pipefail

usage='usage: typecheck-swift.sh <FlutterMacOS.xcframework/macos-arm64_x86_64 dir> <macOS SDK>'
engine=${1:?$usage}
sdk=${2:?$usage}
macos="$(cd "$(dirname "$0")/.." && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

cat > "$tmp/GeneratedPluginRegistrant.swift" <<'SWIFT'
import FlutterMacOS

func RegisterGeneratedPlugins(registry: FlutterPluginRegistry) {}
SWIFT

target=$(sed -n 's/.*MACOSX_DEPLOYMENT_TARGET = \([0-9.]*\);.*/\1/p' \
  "$macos/Runner.xcodeproj/project.pbxproj" | sort -u -t. -k1,1n -k2,2n | head -n 1)
[ -n "$target" ] || { echo "no MACOSX_DEPLOYMENT_TARGET in Runner.xcodeproj" >&2; exit 1; }

swiftc -typecheck -swift-version 5 -target "arm64-apple-macos$target" -sdk "$sdk" -F "$engine" \
  -module-name Runner "$macos"/Runner/*.swift "$tmp/GeneratedPluginRegistrant.swift"
echo "swift typecheck ok: Runner (macOS $target)"
