#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail

script="$(cd "$(dirname "$0")/.." && pwd)/version.sh"
fail() { echo "FAIL: $1" >&2; exit 1; }

out="$(bash "$script" v1.2.3)"
[ "$out" = "$(printf 'name=1.2.3\ncode=10200399\ndeb=1.2.3\nmsix=1.2.3.0')" ] || fail "v1.2.3: $out"

out="$(bash "$script" 0.10.0-rc.1)"
[ "$out" = "$(printf 'name=0.10.0\ncode=1000001\ndeb=0.10.0~rc.1\nmsix=0.10.0.0')" ] || fail "0.10.0-rc.1: $out"

# Every pre-release comes before its release, in its own order: the stores refuse a build whose
# code is not higher than the last one.
code() { bash "$script" "$1" | sed -n 's/^code=//p'; }
[ "$(code v1.2.3-rc.1)" -lt "$(code v1.2.3-rc.2)" ] || fail "rc.1 must come before rc.2"
[ "$(code v1.2.3-rc.2)" -lt "$(code v1.2.3)" ] || fail "rc.2 must come before the release"
[ "$(code v1.2.3)" -lt "$(code v1.2.4-rc.1)" ] || fail "1.2.3 must come before 1.2.4-rc.1"
[ "$(code v209.99.999)" -lt 2100000000 ] || fail "the largest code must stay a valid Android versionCode"

for bad in 1.2 v1.2.3.4 abc 1.100.0 210.0.0 01.2.3 v1.08.0 1.2.03 1.2.3-rc 1.2.3-rc.0 1.2.3-rc.01 \
  1.2.3-rc.99 1.2.3-beta.1; do
  set +e
  err="$(bash "$script" "$bad" 2>&1 >/dev/null)"
  status=$?
  set -e
  [ "$status" -eq 2 ] || fail "$bad: expected exit 2, got $status"
  [ -n "$err" ] || fail "$bad: expected a message on stderr"
done
echo "PASS"
