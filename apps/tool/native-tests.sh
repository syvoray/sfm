#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Runs the native tests this machine can run and names the ones it skips.
set -euo pipefail

apps="$(cd "$(dirname "$0")/.." && pwd)"
ran=0
skip() { echo "SKIP: $1"; }

xcodeproj=false
if ruby -e 'require "xcodeproj"' >/dev/null 2>&1; then xcodeproj=true; fi
darwin_swift=false
if [ "$(uname)" = Darwin ] && command -v swiftc >/dev/null 2>&1; then darwin_swift=true; fi
# The Swift type checks need the engine Flutter downloaded and the macOS SDK (see the
# typecheck-swift.sh of each project); CI compiles the apps for real.
flutter_root=$(flutter --version --machine 2>/dev/null |
  sed -n 's/.*"flutterRoot": *"\([^"]*\)".*/\1/p' || true)
engine="$flutter_root/bin/cache/artifacts/engine"
sdk=$(xcrun --show-sdk-path --sdk macosx 2>/dev/null || true)
swift_check() { # <engine framework dir> [required SDK subfolder]
  $darwin_swift && [ -n "$flutter_root" ] && [ -d "$1" ] && [ -n "$sdk" ] && [ -d "$sdk/${2:-}" ]
}
engine_hint="flutter precache --ios --macos"

# iOS
if $xcodeproj; then
  ruby "$apps/ios/ios/tool/configure_project_test.rb"
  ruby "$apps/ios/ios/tool/sign_project_test.rb"
  ran=$((ran + 2))
else
  skip "iOS project and signing (gem install --user-install --no-document xcodeproj -v 1.28.1)"
fi

ios_engine="$engine/ios/Flutter.xcframework/ios-arm64"
if swift_check "$ios_engine/Flutter.framework" System/iOSSupport; then
  bash "$apps/ios/ios/tool/typecheck-swift.sh" "$ios_engine" "$sdk"
  ran=$((ran + 1))
else
  skip "iOS Swift typecheck (swiftc, a macOS SDK and Flutter's iOS engine: $engine_hint)"
fi

if $darwin_swift; then
  bash "$apps/ios/ios/tool/test-share-inbox.sh"
  ran=$((ran + 1))
else
  skip "iOS share inbox (macOS with swiftc)"
fi

# macOS
if $xcodeproj; then
  ruby "$apps/macos/macos/tool/configure_project_test.rb"
  ran=$((ran + 1))
else
  skip "macOS project configuration (gem install --user-install --no-document xcodeproj -v 1.28.1)"
fi

if $darwin_swift; then
  bash "$apps/macos/macos/tool/test-native.sh"
  ran=$((ran + 1))
else
  skip "macOS native code (macOS with swiftc)"
fi

macos_engine="$engine/darwin-x64/FlutterMacOS.xcframework/macos-arm64_x86_64"
if swift_check "$macos_engine/FlutterMacOS.framework"; then
  bash "$apps/macos/macos/tool/typecheck-swift.sh" "$macos_engine" "$sdk"
  ran=$((ran + 1))
else
  skip "macOS Swift typecheck (swiftc, a macOS SDK and Flutter's macOS engine: $engine_hint)"
fi

# Android
if command -v javac >/dev/null 2>&1 && javac -version >/dev/null 2>&1; then
  bash "$apps/android/android/tool/test-share-store.sh"
  ran=$((ran + 1))
else
  skip "Android share store (a JDK 11 or later)"
fi

# Windows
case "$(uname -s)" in
  MINGW* | MSYS*)
    if command -v cmake >/dev/null; then
      build="$(mktemp -d)"
      cmake -S "$apps/windows/windows/test" -B "$build" >/dev/null
      cmake --build "$build" --config Release >/dev/null
      ctest --test-dir "$build" -C Release --output-on-failure
      ran=$((ran + 1))
    else
      skip "Windows runner helpers (cmake)"
    fi
    ;;
  *) skip "Windows runner helpers (Windows only)" ;;
esac

# Linux
if [ "$(uname -s)" = Linux ] && command -v cmake >/dev/null && pkg-config --exists gtk+-3.0; then
  build="$(mktemp -d)"
  cmake -S "$apps/linux/linux/test" -B "$build" >/dev/null
  cmake --build "$build" >/dev/null
  ctest --test-dir "$build" --output-on-failure
  ran=$((ran + 1))
else
  skip "Linux runner helpers (cmake and libgtk-3-dev)"
fi

echo "native tests: $ran suite(s) ran"
