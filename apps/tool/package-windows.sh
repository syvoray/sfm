#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Builds sfm-<version>-windows-x64.zip, which runs without installing, and, with a code signing
# certificate, sfm-<version>-windows-x64.msix. Windows installs only signed MSIX packages.
# Runs in Git Bash on Windows. Usage: package-windows.sh <version> <out-dir>
set -euo pipefail

usage="usage: package-windows.sh <version> <out-dir>"
version="${1:?$usage}"
out="${2:?$usage}"
tool="$(cd "$(dirname "$0")" && pwd)"
fields="$(bash "$tool/version.sh" "$version")"
field() { sed -n "s/^$1=//p" <<<"$fields"; }
# An assignment, not eval "$(...)": signing-env's exit 2 (secrets incomplete) stops the script here.
signing="$(bash "$tool/signing-env.sh" windows)"
eval "$signing"
mkdir -p "$out"
out="$(cd "$out" && pwd)"

cd "$tool/../windows"
flutter build windows --release --build-name="$(field name)" --build-number="$(field code)"
zip="$out/sfm-$version-windows-x64.zip"
rm -f "$zip"
pwsh -NoProfile -Command "Compress-Archive -Path '$(cygpath -w "$PWD/build/windows/x64/runner/Release")\\*' -DestinationPath '$(cygpath -w "$zip")'"
if [ "$SFM_SIGNED" = 1 ]; then
  dart run msix:create --build-windows false --version "$(field msix)" \
    --certificate-path "$(cygpath -w "$SFM_WINDOWS_CERTIFICATE_PATH")" \
    --certificate-password "$SFM_WINDOWS_CERTIFICATE_PASSWORD" --publisher "$SFM_WINDOWS_PUBLISHER" \
    --sign-msix true --install-certificate false \
    --output-path "$(cygpath -w "$out")" --output-name "sfm-$version-windows-x64"
else
  echo "package-windows: no MSIX without SFM_WINDOWS_CERTIFICATE_PFX_BASE64; Windows installs only signed MSIX packages (the zip runs without installing)" >&2
fi
