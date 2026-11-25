#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Turns a release version (1.2.3, v1.2.3 or v1.2.3-rc.1) into the numbers each package needs.
# Usage: version.sh <version>
# Prints four lines: name=<x.y.z> code=<n> deb=<debian version> msix=<x.y.z.0>
# code (Android versionCode, Apple build number) orders every build the stores see: major*10^7 +
# minor*10^5 + patch*100, plus the release candidate's number, or 99 for the release itself. So
# rc.1 < rc.2 < the release < the next version's candidates, and the largest, 209.99.999, stays
# under Android's limit of 2100000000.
set -euo pipefail

raw="${1:?usage: version.sh <version>}"
# major up to three digits, minor up to two, patch up to three, no leading zeros; rc.1 to rc.99.
re='^(0|[1-9][0-9]{0,2})\.(0|[1-9][0-9]?)\.(0|[1-9][0-9]{0,2})(-rc\.([1-9][0-9]?))?$'
if ! [[ "${raw#v}" =~ $re ]]; then
  echo "not a version: $raw (major.minor.patch with an optional -rc.N, no leading zeros)" >&2
  exit 2
fi
major="${BASH_REMATCH[1]}"
minor="${BASH_REMATCH[2]}"
patch="${BASH_REMATCH[3]}"
rc="${BASH_REMATCH[5]}"
if [ "$major" -gt 209 ] || [ "${rc:-0}" -gt 98 ]; then
  echo "version out of range: $raw (major up to 209, release candidates rc.1 to rc.98)" >&2
  exit 2
fi

core="$major.$minor.$patch"
echo "name=$core"
echo "code=$((major * 10000000 + minor * 100000 + patch * 100 + ${rc:-99}))"
if [ -n "$rc" ]; then echo "deb=$core~rc.$rc"; else echo "deb=$core"; fi
echo "msix=$core.0"
