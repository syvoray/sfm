#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Runs every test of the local AI kit. Usage: run.sh
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
failed=0
for f in "$here"/*.test.sh; do
  name="$(basename "$f")"
  if out="$(bash "$f" 2>&1)"; then
    echo "ok   $name"
  else
    echo "FAIL $name"
    echo "$out" | sed 's/^/     /'
    failed=1
  fi
done
[ "$failed" -eq 0 ] || exit 1
echo "KIT TESTS PASS"
