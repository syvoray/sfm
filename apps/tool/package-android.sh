#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Builds sfm-<version>-android.aab and sfm-<version>-android.apk. Signs with the upload key when
# signing-env.sh finds it; otherwise Gradle signs with the debug key, which Google Play refuses.
# Usage: package-android.sh <version> <out-dir>
set -euo pipefail

usage="usage: package-android.sh <version> <out-dir>"
version="${1:?$usage}"
out="${2:?$usage}"
tool="$(cd "$(dirname "$0")" && pwd)"
fields="$(bash "$tool/version.sh" "$version")"
field() { sed -n "s/^$1=//p" <<<"$fields"; }
# An assignment, not eval "$(...)": signing-env's exit 2 (secrets incomplete) stops the script here.
signing="$(bash "$tool/signing-env.sh" android)"
eval "$signing"
mkdir -p "$out"
out="$(cd "$out" && pwd)"

cd "$tool/../android"
flutter build appbundle --release --build-name="$(field name)" --build-number="$(field code)"
flutter build apk --release --build-name="$(field name)" --build-number="$(field code)"
cp build/app/outputs/bundle/release/app-release.aab "$out/sfm-$version-android.aab"
cp build/app/outputs/flutter-apk/app-release.apk "$out/sfm-$version-android.apk"
if [ "$SFM_SIGNED" != 1 ]; then
  echo "package-android: signed with the debug key; Google Play does not accept this AAB" >&2
fi
