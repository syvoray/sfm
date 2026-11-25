#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Builds sfm-<version>-ios.ipa for App Store Connect (TestFlight and the App Store). iOS installs
# only apps signed by an Apple Developer Program team: without the signing secrets this script
# only proves that the app compiles and says why there is no IPA.
# Usage: package-ios.sh <version> <out-dir>
set -euo pipefail

usage="usage: package-ios.sh <version> <out-dir>"
version="${1:?$usage}"
out="${2:?$usage}"
tool="$(cd "$(dirname "$0")" && pwd)"
ios="$(cd "$tool/../ios" && pwd)"
fields="$(bash "$tool/version.sh" "$version")"
field() { sed -n "s/^$1=//p" <<<"$fields"; }
# An assignment, not eval "$(...)": signing-env's exit 2 (secrets incomplete) stops the script here.
signing="$(bash "$tool/signing-env.sh" ios)"
eval "$signing"
# The app never writes to the photo library; this keeps the plugin's photo permission code out.
export BYPASS_PERMISSION_IOSADDTOPHOTOLIBRARY=1 BYPASS_PERMISSION_IOSCHANGEPHOTOLIBRARY=1
cd "$ios"

if [ "$SFM_SIGNED" != 1 ]; then
  flutter build ios --release --no-codesign --build-name="$(field name)" --build-number="$(field code)"
  echo "package-ios: no IPA without SFM_IOS_CERTIFICATE_P12_BASE64; iOS installs only apps signed by an Apple Developer Program team" >&2
  exit 0
fi

mkdir -p "$out"
out="$(cd "$out" && pwd)"
stage="$(mktemp -d)"
keychain="$stage/sfm-signing.keychain-db"
# sign_project.rb changes the project for this build only: a copy puts it back afterwards, so
# that uncommitted work in it survives a local run.
project=ios/Runner.xcodeproj/project.pbxproj
cp "$project" "$stage/project.pbxproj"
cleanup() {
  security delete-keychain "$keychain" >/dev/null 2>&1 || true
  cp "$stage/project.pbxproj" "$project" 2>/dev/null || true
  rm -rf "$stage"
}
trap cleanup EXIT

security create-keychain -p "" "$keychain"
security set-keychain-settings "$keychain"
security unlock-keychain -p "" "$keychain"
security import "$SFM_IOS_CERTIFICATE_PATH" -k "$keychain" -P "$SFM_IOS_CERTIFICATE_PASSWORD" -T /usr/bin/codesign
security set-key-partition-list -S apple-tool:,apple: -s -k "" "$keychain" >/dev/null
# The existing keychains are split into words on purpose: each is one argument.
# shellcheck disable=SC2046
security list-keychains -d user -s "$keychain" $(security list-keychains -d user | tr -d '"')

profiles="$HOME/Library/MobileDevice/Provisioning Profiles"
mkdir -p "$profiles"
# install_profile <file>: installs a provisioning profile and prints its name.
install_profile() {
  local plist="$stage/profile.plist" name
  security cms -D -i "$1" >"$plist"
  name="$(plutil -extract Name raw -o - "$plist")"
  case "$name" in
    *[!A-Za-z0-9\ ._-]*) echo "package-ios: profile name '$name' may only use letters, digits, spaces, dots, dashes and underscores" >&2; exit 2 ;;
  esac
  cp "$1" "$profiles/$(plutil -extract UUID raw -o - "$plist").mobileprovision"
  echo "$name"
}
app_profile="$(install_profile "$SFM_IOS_PROFILE_PATH")"
share_profile="$(install_profile "$SFM_IOS_SHARE_PROFILE_PATH")"

ruby ios/tool/sign_project.rb "$SFM_APPLE_TEAM_ID" "$app_profile" "$share_profile"
sed -e "s/@TEAM_ID@/$SFM_APPLE_TEAM_ID/" -e "s/@APP_PROFILE@/$app_profile/" -e "s/@SHARE_PROFILE@/$share_profile/" \
  ios/ExportOptions.plist.tmpl >"$stage/ExportOptions.plist"
flutter build ipa --release --build-name="$(field name)" --build-number="$(field code)" \
  --export-options-plist="$stage/ExportOptions.plist"
cp build/ios/ipa/*.ipa "$out/sfm-$version-ios.ipa"
