#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Attaches the app packages in <dir> to the GitHub release of <tag>. The release is created by the
# server release workflow on the same tag; this script never creates one. It waits for it, then
# uploads every file plus SHA256SUMS-apps.txt. Usage: attach-release.sh <tag> <dir>
# SFM_RELEASE_WAIT_SECONDS (default 1800) and SFM_RELEASE_POLL_SECONDS (default 30) tune the wait.
set -euo pipefail

usage="usage: attach-release.sh <tag> <dir>"
tag="${1:?$usage}"
dir="${2:?$usage}"
wait_total="${SFM_RELEASE_WAIT_SECONDS:-1800}"
poll="${SFM_RELEASE_POLL_SECONDS:-30}"

files=()
for f in "$dir"/*; do
  [ -f "$f" ] && [ "$(basename "$f")" != SHA256SUMS-apps.txt ] && files+=("$f")
done
[ "${#files[@]}" -gt 0 ] || { echo "attach-release: no packages in $dir" >&2; exit 2; }
if command -v sha256sum >/dev/null; then sum=(sha256sum); else sum=(shasum -a 256); fi
(cd "$dir" && for f in "${files[@]}"; do "${sum[@]}" "$(basename "$f")"; done) >"$dir/SHA256SUMS-apps.txt"

waited=0
until gh release view "$tag" --json tagName >/dev/null 2>&1; do
  if [ "$waited" -ge "$wait_total" ]; then
    echo "attach-release: release $tag does not exist after ${wait_total}s; it is created by the server release workflow on the same tag, which must run first" >&2
    exit 1
  fi
  sleep "$poll"
  waited=$((waited + poll))
done
gh release upload "$tag" "${files[@]}" "$dir/SHA256SUMS-apps.txt" --clobber
echo "attach-release: attached ${#files[@]} package(s) to $tag"
