#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Builds SFM.app and packs it with package-dmg.sh. Usage: package-macos.sh <version> <out-dir>
set -euo pipefail

usage="usage: package-macos.sh <version> <out-dir>"
version="${1:?$usage}"
out="${2:?$usage}"
tool="$(cd "$(dirname "$0")" && pwd)"
fields="$(bash "$tool/version.sh" "$version")"
field() { sed -n "s/^$1=//p" <<<"$fields"; }
# An assignment, not eval "$(...)": signing-env's exit 2 (secrets incomplete) stops the script here.
signing="$(bash "$tool/signing-env.sh" macos)"
eval "$signing"

(cd "$tool/../macos" && flutter build macos --release --build-name="$(field name)" --build-number="$(field code)")
bash "$tool/package-dmg.sh" "$tool/../macos/build/macos/Build/Products/Release/SFM.app" "$version" "$out"
