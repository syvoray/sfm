#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail

script="$(cd "$(dirname "$0")/.." && pwd)/signing-env.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fail() { echo "FAIL: $1" >&2; exit 1; }
# Run with a clean environment so secrets of the calling shell never leak into the test.
run() { env -i PATH="$PATH" SFM_SIGNING_DIR="$tmp/keys" "$@" bash "$script" android; }

# Absent secrets: unsigned build, exit 0, one line saying why.
out="$(run 2>"$tmp/err")"
[ "$out" = "export SFM_SIGNED=0" ] || fail "absent: stdout = $out"
grep -q 'SFM_ANDROID_KEYSTORE_BASE64 not set' "$tmp/err" || fail "absent: stderr = $(cat "$tmp/err")"

# Complete secrets: the keystore is written with mode 600 and nothing secret is printed.
blob="$(printf 'not-a-real-keystore' | base64)"
out="$(run SFM_ANDROID_KEYSTORE_BASE64="$blob" SFM_ANDROID_KEYSTORE_PASSWORD=pw-store-123 \
  SFM_ANDROID_KEY_ALIAS=upload SFM_ANDROID_KEY_PASSWORD=pw-key-456 2>"$tmp/err")"
eval "$out"
[ "${SFM_SIGNED:-}" = 1 ] || fail "complete: SFM_SIGNED = ${SFM_SIGNED:-}"
[ "$(cat "$SFM_ANDROID_KEYSTORE_PATH")" = 'not-a-real-keystore' ] || fail "keystore content"
[ -n "$(find "$SFM_ANDROID_KEYSTORE_PATH" -perm 600)" ] || fail "keystore mode is not 600"
[ -n "$(find "$tmp/keys" -maxdepth 0 -perm 700)" ] || fail "the secrets folder mode is not 700"
for secret in "$blob" pw-store-123 pw-key-456 not-a-real-keystore; do
  if grep -qF -- "$secret" "$tmp/err" || grep -qF -- "$secret" <<<"$out"; then fail "output leaks $secret"; fi
done

# Incomplete secrets: exit 2 naming the missing variable.
set +e
run SFM_ANDROID_KEYSTORE_BASE64="$blob" SFM_ANDROID_KEYSTORE_PASSWORD=x SFM_ANDROID_KEY_PASSWORD=y >/dev/null 2>"$tmp/err"
code=$?
set -e
[ "$code" -eq 2 ] || fail "incomplete: exit $code"
grep -qx 'signing: SFM_ANDROID_KEY_ALIAS is required when SFM_ANDROID_KEYSTORE_BASE64 is set' "$tmp/err" \
  || fail "incomplete: stderr = $(cat "$tmp/err")"

# Garbage instead of base64: exit 2.
set +e
run SFM_ANDROID_KEYSTORE_BASE64='%%%' SFM_ANDROID_KEYSTORE_PASSWORD=x SFM_ANDROID_KEY_ALIAS=a \
  SFM_ANDROID_KEY_PASSWORD=y >/dev/null 2>"$tmp/err"
code=$?
set -e
[ "$code" -eq 2 ] || fail "garbage: exit $code"
grep -q 'SFM_ANDROID_KEYSTORE_BASE64 is not valid base64' "$tmp/err" || fail "garbage: stderr = $(cat "$tmp/err")"

# macOS: notarization is optional, but a notary key without its ids fails before any secret is
# written; a whole set writes the key next to the certificate.
mac() { env -i PATH="$PATH" SFM_SIGNING_DIR="$tmp/mac" SFM_MACOS_CERTIFICATE_P12_BASE64="$blob" \
  SFM_MACOS_CERTIFICATE_PASSWORD=pw SFM_MACOS_SIGN_IDENTITY='Developer ID Application: Example (ABCDE12345)' \
  SFM_APPLE_NOTARY_KEY_BASE64="$(printf 'not-a-real-p8' | base64)" "$@" bash "$script" macos; }
set +e
mac SFM_APPLE_NOTARY_KEY_ID=KEY123 >/dev/null 2>"$tmp/err"
code=$?
set -e
[ "$code" -eq 2 ] || fail "notary: exit $code"
grep -qx 'signing: SFM_APPLE_NOTARY_ISSUER_ID is required when SFM_APPLE_NOTARY_KEY_BASE64 is set' "$tmp/err" \
  || fail "notary: stderr = $(cat "$tmp/err")"
[ -z "$(ls -A "$tmp/mac" 2>/dev/null)" ] || fail "notary: secrets written before every check passed: $(ls "$tmp/mac")"
out="$(mac SFM_APPLE_NOTARY_KEY_ID=KEY123 SFM_APPLE_NOTARY_ISSUER_ID=issuer-1 2>/dev/null)"
eval "$out"
[ "${SFM_SIGNED:-}" = 1 ] || fail "notary: SFM_SIGNED = ${SFM_SIGNED:-}"
[ "$(cat "$SFM_APPLE_NOTARY_KEY_PATH")" = 'not-a-real-p8' ] || fail "notary key content"
[ -n "$(find "$SFM_APPLE_NOTARY_KEY_PATH" -perm 600)" ] || fail "notary key mode is not 600"

echo "PASS"
