#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# typecheck-swift.sh <Flutter.xcframework/ios-arm64 dir> <macOS SDK>
#
# Type-checks the Swift of the Runner and of the ShareExtension without Xcode, at the project's
# deployment target and in Swift 5, the targets' SWIFT_VERSION: against the Flutter.framework
# headers of the engine Flutter downloaded and the iOS frameworks the macOS SDK ships for Mac
# Catalyst. GeneratedPluginRegistrant, which flutter writes at build time, is declared by a stub.
# CI compiles the app for real (flutter build ios).
set -euo pipefail

usage='usage: typecheck-swift.sh <Flutter.xcframework/ios-arm64 dir> <macOS SDK>'
engine=${1:?$usage}
sdk=${2:?$usage}
ios="$(cd "$(dirname "$0")/.." && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

cat > "$tmp/GeneratedPluginRegistrant.h" <<'HEADER'
#import <Flutter/Flutter.h>
@interface GeneratedPluginRegistrant : NSObject
+ (void)registerWithRegistry:(NSObject<FlutterPluginRegistry>*)registry;
@end
HEADER

target=$(sed -n 's/.*IPHONEOS_DEPLOYMENT_TARGET = \([0-9.]*\);.*/\1/p' \
  "$ios/Runner.xcodeproj/project.pbxproj" | sort -u -t. -k1,1n -k2,2n | head -n 1)
[ -n "$target" ] || { echo "no IPHONEOS_DEPLOYMENT_TARGET in Runner.xcodeproj" >&2; exit 1; }

common=(-typecheck -swift-version 5 -target "arm64-apple-ios$target-macabi" -sdk "$sdk"
  -Fsystem "$sdk/System/iOSSupport/System/Library/Frameworks"
  -I "$sdk/System/iOSSupport/usr/include")
swiftc "${common[@]}" -F "$engine" -import-objc-header "$tmp/GeneratedPluginRegistrant.h" \
  -module-name Runner "$ios"/Runner/*.swift "$ios"/Shared/*.swift
swiftc "${common[@]}" -module-name ShareExtension \
  "$ios"/ShareExtension/*.swift "$ios"/Shared/*.swift
echo "swift typecheck ok: Runner and ShareExtension (iOS $target, Mac Catalyst SDK)"
