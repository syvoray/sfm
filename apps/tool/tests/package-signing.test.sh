#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# With half of a platform's signing secrets, each packaging script stops, naming what is missing,
# before it builds anything: never an unsigned package that passes for a release.
set -euo pipefail

src="$(cd "$(dirname "$0")/.." && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fail() { echo "FAIL: $1" >&2; exit 1; }

# A copy of apps/tool beside empty platform projects, and a flutter that logs any build.
mkdir -p "$tmp/apps/android" "$tmp/apps/ios" "$tmp/apps/macos" "$tmp/apps/windows" "$tmp/bin"
cp -R "$src" "$tmp/apps/tool"
printf '#!/usr/bin/env bash\necho "$*" >>"%s/flutter.log"\n' "$tmp" >"$tmp/bin/flutter"
chmod +x "$tmp/bin/flutter"
blob="$(printf 'not-a-real-key' | base64)"

# run <platform> <VAR=value>...: the platform's script with these secrets only.
code=0
run() {
  local platform=$1
  shift
  set +e
  env -i PATH="$tmp/bin:$PATH" HOME="$HOME" SFM_SIGNING_DIR="$tmp/keys" "$@" \
    bash "$tmp/apps/tool/package-$platform.sh" 1.2.3 "$tmp/dist-$platform" >/dev/null 2>"$tmp/err"
  code=$?
  set -e
}

run android SFM_ANDROID_KEYSTORE_BASE64="$blob" SFM_ANDROID_KEYSTORE_PASSWORD=pw \
  SFM_ANDROID_KEY_PASSWORD=pw
[ "$code" -eq 2 ] || fail "android: exit $code"
grep -q 'SFM_ANDROID_KEY_ALIAS is required' "$tmp/err" || fail "android: $(cat "$tmp/err")"

run ios SFM_IOS_CERTIFICATE_P12_BASE64="$blob" SFM_IOS_CERTIFICATE_PASSWORD=pw
[ "$code" -eq 2 ] || fail "ios: exit $code"
grep -q 'SFM_IOS_PROFILE_BASE64 is required' "$tmp/err" || fail "ios: $(cat "$tmp/err")"

run macos SFM_MACOS_CERTIFICATE_P12_BASE64="$blob" SFM_MACOS_CERTIFICATE_PASSWORD=pw
[ "$code" -eq 2 ] || fail "macos: exit $code"
grep -q 'SFM_MACOS_SIGN_IDENTITY is required' "$tmp/err" || fail "macos: $(cat "$tmp/err")"

# A whole Developer ID set with half of the notary key is not an unsigned DMG either.
run macos SFM_MACOS_CERTIFICATE_P12_BASE64="$blob" SFM_MACOS_CERTIFICATE_PASSWORD=pw \
  SFM_MACOS_SIGN_IDENTITY='Developer ID Application: Example (ABCDE12345)' \
  SFM_APPLE_NOTARY_KEY_BASE64="$blob"
[ "$code" -eq 2 ] || fail "macos notary: exit $code"
grep -q 'SFM_APPLE_NOTARY_KEY_ID is required' "$tmp/err" || fail "macos notary: $(cat "$tmp/err")"
[ -z "$(ls -A "$tmp/keys" 2>/dev/null)" ] || fail "secrets were decoded before every check passed"

run windows SFM_WINDOWS_CERTIFICATE_PFX_BASE64="$blob" SFM_WINDOWS_CERTIFICATE_PASSWORD=pw
[ "$code" -eq 2 ] || fail "windows: exit $code"
grep -q 'SFM_WINDOWS_PUBLISHER is required' "$tmp/err" || fail "windows: $(cat "$tmp/err")"

[ ! -e "$tmp/flutter.log" ] || fail "a script built before it stopped: $(cat "$tmp/flutter.log")"
for platform in android ios macos windows; do
  [ -z "$(ls -A "$tmp/dist-$platform" 2>/dev/null)" ] || fail "$platform left packages"
done
echo "PASS"
