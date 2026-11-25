#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail

if ! command -v hdiutil >/dev/null; then echo "SKIP: hdiutil not available (macOS only)"; exit 0; fi
script="$(cd "$(dirname "$0")/.." && pwd)/package-dmg.sh"
tmp="$(mktemp -d)"
mnt="$tmp/mnt"
cleanup() { hdiutil detach -quiet "$mnt" >/dev/null 2>&1 || true; rm -rf "$tmp"; }
trap cleanup EXIT
fail() { echo "FAIL: $1" >&2; exit 1; }

app="$tmp/build/SFM.app"
mkdir -p "$app/Contents/MacOS"
printf '#!/bin/sh\necho sfm\n' >"$app/Contents/MacOS/SFM"
chmod +x "$app/Contents/MacOS/SFM"
printf '<?xml version="1.0" encoding="UTF-8"?>\n<plist version="1.0"><dict><key>CFBundleExecutable</key><string>SFM</string></dict></plist>\n' >"$app/Contents/Info.plist"

out="$(env -u SFM_SIGNED bash "$script" "$app" 1.2.3 "$tmp/dist" 2>"$tmp/err")" || fail "exit $?: $(cat "$tmp/err")"
[ "$out" = "$tmp/dist/sfm-1.2.3-macos.dmg" ] || fail "printed $out"
[ -f "$out" ] || fail "no dmg"
grep -q 'not signed with Developer ID' "$tmp/err" || fail "missing unsigned notice: $(cat "$tmp/err")"

mkdir -p "$mnt"
hdiutil attach -quiet -nobrowse -readonly -mountpoint "$mnt" "$out"
[ -x "$mnt/SFM.app/Contents/MacOS/SFM" ] || fail "SFM.app missing from the image"
[ "$(readlink "$mnt/Applications")" = /Applications ] || fail "Applications link missing"
echo "PASS"
