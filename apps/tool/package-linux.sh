#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Builds the Linux bundle and packs it as a deb and an AppImage. Usage: package-linux.sh <version> <out-dir>
set -euo pipefail

usage="usage: package-linux.sh <version> <out-dir>"
version="${1:?$usage}"
out="${2:?$usage}"
tool="$(cd "$(dirname "$0")" && pwd)"
fields="$(bash "$tool/version.sh" "$version")"
field() { sed -n "s/^$1=//p" <<<"$fields"; }

(cd "$tool/../linux" && flutter build linux --release --build-name="$(field name)" --build-number="$(field code)")
bundle="$tool/../linux/build/linux/x64/release/bundle"
bash "$tool/package-deb.sh" "$bundle" "$version" "$out"
bash "$tool/package-appimage.sh" "$bundle" "$version" "$out"
