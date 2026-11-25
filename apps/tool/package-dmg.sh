#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Packs SFM.app into sfm-<version>-macos.dmg. Signs with Developer ID and notarizes only
# when the signing environment (signing-env.sh macos) says so; otherwise the app keeps the
# ad-hoc signature from the build. Usage: package-dmg.sh <SFM.app> <version> <out-dir>
set -euo pipefail

app="${1:?usage: package-dmg.sh <SFM.app> <version> <out-dir>}"
version="${2:?usage: package-dmg.sh <SFM.app> <version> <out-dir>}"
out="${3:?usage: package-dmg.sh <SFM.app> <version> <out-dir>}"
entitlements="${SFM_MACOS_ENTITLEMENTS:-$(cd "$(dirname "$0")/.." && pwd)/macos/macos/Runner/Release.entitlements}"

[ -d "$app" ] || { echo "package-dmg: no such app: $app" >&2; exit 2; }
mkdir -p "$out"
stage="$(mktemp -d)"
keychain=""
cleanup() {
  rm -rf "$stage"
  if [ -n "$keychain" ]; then security delete-keychain "$keychain" >/dev/null 2>&1 || true; fi
}
trap cleanup EXIT

name="$(basename "$app")"
cp -R "$app" "$stage/$name"
ln -s /Applications "$stage/Applications"

if [ "${SFM_SIGNED:-0}" = 1 ]; then
  keychain="$stage/../sfm-signing-$$.keychain-db"
  security create-keychain -p "" "$keychain"
  security set-keychain-settings "$keychain"
  security unlock-keychain -p "" "$keychain"
  security import "$SFM_MACOS_CERTIFICATE_PATH" -k "$keychain" -P "$SFM_MACOS_CERTIFICATE_PASSWORD" -T /usr/bin/codesign
  security set-key-partition-list -S apple-tool:,apple: -s -k "" "$keychain" >/dev/null
  # The existing keychains are split into words on purpose: each is one argument.
  # shellcheck disable=SC2046
  security list-keychains -d user -s "$keychain" $(security list-keychains -d user | tr -d '"')
  # Nested code first, the app last; --deep is not used for signing.
  find "$stage/$name/Contents/Frameworks" -depth \( -name '*.framework' -o -name '*.dylib' \) -print0 2>/dev/null |
    while IFS= read -r -d '' nested; do
      codesign --force --timestamp --options runtime --sign "$SFM_MACOS_SIGN_IDENTITY" "$nested"
    done
  codesign --force --timestamp --options runtime --entitlements "$entitlements" \
    --sign "$SFM_MACOS_SIGN_IDENTITY" "$stage/$name"
else
  echo "package-dmg: not signed with Developer ID (SFM_SIGNED is not 1); macOS will ask the user to allow the app" >&2
fi

dmg="$out/sfm-$version-macos.dmg"
hdiutil create -quiet -volname "SFM $version" -srcfolder "$stage" -ov -format UDZO "$dmg"

if [ "${SFM_SIGNED:-0}" = 1 ]; then
  codesign --force --timestamp --sign "$SFM_MACOS_SIGN_IDENTITY" "$dmg"
  if [ -n "${SFM_APPLE_NOTARY_KEY_PATH:-}" ]; then
    xcrun notarytool submit "$dmg" --key "$SFM_APPLE_NOTARY_KEY_PATH" \
      --key-id "$SFM_APPLE_NOTARY_KEY_ID" --issuer "$SFM_APPLE_NOTARY_ISSUER_ID" --wait
    xcrun stapler staple "$dmg"
  else
    echo "package-dmg: signed but not notarized (SFM_APPLE_NOTARY_KEY_BASE64 not set)" >&2
  fi
fi
echo "$dmg"
