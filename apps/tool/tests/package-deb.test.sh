#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail

if ! command -v dpkg-deb >/dev/null; then echo "SKIP: dpkg-deb not available (Debian or Ubuntu only)"; exit 0; fi
script="$(cd "$(dirname "$0")/.." && pwd)/package-deb.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fail() { echo "FAIL: $1" >&2; exit 1; }

bundle="$tmp/bundle"
mkdir -p "$bundle/lib" "$bundle/data/flutter_assets"
printf '#!/bin/sh\necho sfm\n' >"$bundle/sfm"
chmod +x "$bundle/sfm"
printf 'stub' >"$bundle/lib/libapp.so"
printf '{}' >"$bundle/data/flutter_assets/AssetManifest.json"

out="$(bash "$script" "$bundle" v1.2.3-rc.1 "$tmp/dist")" || fail "exit $?"
[ "$out" = "$tmp/dist/sfm_1.2.3~rc.1_amd64.deb" ] || fail "printed $out"
[ "$(dpkg-deb --field "$out" Package)" = sfm ] || fail "Package field"
[ "$(dpkg-deb --field "$out" Version)" = '1.2.3~rc.1' ] || fail "Version field"
[ "$(dpkg-deb --field "$out" Architecture)" = amd64 ] || fail "Architecture field"
dpkg-deb --field "$out" Depends | grep -qF 'libgtk-3-0t64 | libgtk-3-0' || fail "Depends field"
# audioplayers (P08) links GStreamer; record (P09) runs parecord, pactl and ffmpeg for voice notes.
dpkg-deb --field "$out" Depends | grep -qF 'libgstreamer-plugins-base1.0-0' || fail "Depends must name GStreamer"
[ "$(dpkg-deb --field "$out" Recommends)" = 'gstreamer1.0-plugins-good, pulseaudio-utils, ffmpeg' ] || fail "Recommends field"

contents="$(dpkg-deb --contents "$out")"
for path in ./usr/lib/sfm/sfm ./usr/lib/sfm/lib/libapp.so ./usr/lib/sfm/data/flutter_assets/AssetManifest.json \
  ./usr/share/applications/com.syvoray.sfm.desktop ./usr/share/icons/hicolor/512x512/apps/com.syvoray.sfm.png \
  ./usr/share/metainfo/com.syvoray.sfm.metainfo.xml ./usr/share/doc/sfm/copyright; do
  grep -q " $path\$" <<<"$contents" || fail "missing $path"
done
grep -q ' ./usr/bin/sfm -> ../lib/sfm/sfm$' <<<"$contents" || fail "usr/bin/sfm must link to ../lib/sfm/sfm"
grep -q '^-rwxr-xr-x root/root .* ./usr/lib/sfm/sfm$' <<<"$contents" || fail "sfm must be executable and owned by root"
if grep -v ' root/root ' <<<"$contents" | grep -q .; then fail "every entry must be owned by root"; fi
echo "PASS"
