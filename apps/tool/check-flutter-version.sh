#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Checks that the Flutter on the PATH (or $FLUTTER) is the version apps/.fvmrc pins.
#
# Usage: check-flutter-version.sh [fvmrc]   (default: apps/.fvmrc)
# Exit status: 0 when the versions match; 1 when they differ or Flutter is missing; 2 when the
# file pins no version.
set -euo pipefail

fvmrc="${1:-apps/.fvmrc}"
flutter="${FLUTTER:-flutter}"

pinned="$(sed -n 's/.*"flutter"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p' "$fvmrc")"
if [ -z "$pinned" ]; then
  echo 'apps/.fvmrc has no "flutter" version' >&2
  exit 2
fi

if ! command -v "$flutter" >/dev/null 2>&1; then
  echo "flutter not found; install Flutter $pinned (see apps/README.md)" >&2
  exit 1
fi

found="$("$flutter" --version --machine | sed -n 's/.*"frameworkVersion"[[:space:]]*:[[:space:]]*"\([^"]*\)".*/\1/p')"
if [ "$found" != "$pinned" ]; then
  echo "flutter ${found:-(unknown)} found, apps/.fvmrc pins $pinned" >&2
  exit 1
fi
echo "flutter $pinned ok"
