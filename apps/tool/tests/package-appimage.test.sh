#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail

if [ "$(uname -s)-$(uname -m)" != Linux-x86_64 ]; then echo "SKIP: AppImage packaging runs on Linux x86_64 only"; exit 0; fi
script="$(cd "$(dirname "$0")/.." && pwd)/package-appimage.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fail() { echo "FAIL: $1" >&2; exit 1; }

bundle="$tmp/bundle"
mkdir -p "$bundle/lib"
printf '#!/bin/sh\necho "sfm $*"\n' >"$bundle/sfm"
chmod +x "$bundle/sfm"
printf 'stub' >"$bundle/lib/libapp.so"

out="$(bash "$script" "$bundle" 1.2.3 "$tmp/dist")" || fail "exit $?"
[ "$out" = "$tmp/dist/sfm-1.2.3-x86_64.AppImage" ] || fail "printed $out"
[ -x "$out" ] || fail "the AppImage must be executable"

(cd "$tmp" && "$out" --appimage-extract >/dev/null)
root="$tmp/squashfs-root"
for path in AppRun com.syvoray.sfm.desktop com.syvoray.sfm.png usr/lib/sfm/sfm usr/lib/sfm/lib/libapp.so \
  usr/share/metainfo/com.syvoray.sfm.metainfo.xml; do
  [ -e "$root/$path" ] || fail "missing $path"
done
[ "$("$root/AppRun" --version)" = "sfm --version" ] || fail "AppRun must start usr/lib/sfm/sfm with the arguments"

# A tampered cached tool is refused instead of used.
cache="${SFM_TOOL_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/sfm-tools}"
cp "$cache/runtime-x86_64" "$tmp/runtime.bak"
printf 'x' >>"$cache/runtime-x86_64"
set +e
err="$(bash "$script" "$bundle" 1.2.3 "$tmp/dist2" 2>&1 >/dev/null)"
code=$?
set -e
cp "$tmp/runtime.bak" "$cache/runtime-x86_64"
[ "$code" -eq 2 ] || fail "a tampered runtime must stop the build, got exit $code"
grep -q 'runtime-x86_64 changed upstream' <<<"$err" || fail "message: $err"
echo "PASS"
