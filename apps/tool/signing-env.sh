#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Turns the signing secrets of one platform into files and prints the shell lines that
# point the packaging scripts at them. Values never reach stdout or stderr.
# Usage: signing="$(bash apps/tool/signing-env.sh <android|ios|macos|windows>)"; eval "$signing"
# (the assignment keeps the exit status, which set -e turns into the caller's; eval "$(...)" drops it).
# Prints "export SFM_SIGNED=1" and the file paths when the platform's secrets are set,
# "export SFM_SIGNED=0" when they are absent, and exits 2 when they are incomplete.
set -euo pipefail

platform="${1:?usage: signing-env.sh <android|ios|macos|windows>}"
dir="${SFM_SIGNING_DIR:-${RUNNER_TEMP:-${TMPDIR:-/tmp}}/sfm-signing}"

# What each platform needs: the base64 secret that switches signing on, the companion
# variables, and the files to write as "<variable>:<file name>:<exported path variable>".
case "$platform" in
  android)
    trigger=SFM_ANDROID_KEYSTORE_BASE64
    required="SFM_ANDROID_KEYSTORE_PASSWORD SFM_ANDROID_KEY_ALIAS SFM_ANDROID_KEY_PASSWORD"
    files="SFM_ANDROID_KEYSTORE_BASE64:upload.jks:SFM_ANDROID_KEYSTORE_PATH"
    ;;
  ios)
    trigger=SFM_IOS_CERTIFICATE_P12_BASE64
    required="SFM_IOS_CERTIFICATE_PASSWORD SFM_IOS_PROFILE_BASE64 SFM_IOS_SHARE_PROFILE_BASE64 SFM_APPLE_TEAM_ID"
    files="SFM_IOS_CERTIFICATE_P12_BASE64:ios.p12:SFM_IOS_CERTIFICATE_PATH SFM_IOS_PROFILE_BASE64:app.mobileprovision:SFM_IOS_PROFILE_PATH SFM_IOS_SHARE_PROFILE_BASE64:share.mobileprovision:SFM_IOS_SHARE_PROFILE_PATH"
    ;;
  macos)
    trigger=SFM_MACOS_CERTIFICATE_P12_BASE64
    required="SFM_MACOS_CERTIFICATE_PASSWORD SFM_MACOS_SIGN_IDENTITY"
    files="SFM_MACOS_CERTIFICATE_P12_BASE64:developer-id.p12:SFM_MACOS_CERTIFICATE_PATH"
    ;;
  windows)
    trigger=SFM_WINDOWS_CERTIFICATE_PFX_BASE64
    required="SFM_WINDOWS_CERTIFICATE_PASSWORD SFM_WINDOWS_PUBLISHER"
    files="SFM_WINDOWS_CERTIFICATE_PFX_BASE64:windows.pfx:SFM_WINDOWS_CERTIFICATE_PATH"
    ;;
  *)
    echo "signing: unknown platform $platform" >&2
    exit 2
    ;;
esac

value_of() { eval "printf '%s' \"\${$1:-}\""; }

if [ -z "$(value_of "$trigger")" ]; then
  echo "signing: $trigger not set; building $platform without a release signature" >&2
  echo "export SFM_SIGNED=0"
  exit 0
fi
for name in $required; do
  if [ -z "$(value_of "$name")" ]; then
    echo "signing: $name is required when $trigger is set" >&2
    exit 2
  fi
done
# macOS notarization is optional on top of the Developer ID signature. Every check comes before
# the first secret is written, so a failure leaves none behind.
if [ "$platform" = macos ] && [ -n "${SFM_APPLE_NOTARY_KEY_BASE64:-}" ]; then
  for name in SFM_APPLE_NOTARY_KEY_ID SFM_APPLE_NOTARY_ISSUER_ID; do
    if [ -z "$(value_of "$name")" ]; then
      echo "signing: $name is required when SFM_APPLE_NOTARY_KEY_BASE64 is set" >&2
      exit 2
    fi
  done
  files="$files SFM_APPLE_NOTARY_KEY_BASE64:notary.p8:SFM_APPLE_NOTARY_KEY_PATH"
fi

mkdir -p "$dir"
chmod 700 "$dir"
for spec in $files; do
  name="${spec%%:*}"
  rest="${spec#*:}"
  file="$dir/${rest%%:*}"
  export_name="${rest#*:}"
  if ! value_of "$name" | base64 --decode >"$file" 2>/dev/null; then
    rm -f "$file"
    echo "signing: $name is not valid base64" >&2
    exit 2
  fi
  chmod 600 "$file"
  echo "export $export_name='$file'"
done

echo "signing: $platform release signature enabled" >&2
echo "export SFM_SIGNED=1"
