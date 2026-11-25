#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Compiles ShareStore.java with its tests and runs them (a JDK 11 or later). ShareStore compiles
# against Java 8's library, the part of Java that Android offers to the app.
set -euo pipefail

android="$(cd "$(dirname "$0")/.." && pwd)"
out="$(mktemp -d)"
trap 'rm -rf "$out"' EXIT
javac -encoding UTF-8 -Xlint:all,-options -Werror --release 8 -d "$out" \
  "$android/app/src/main/java/com/syvoray/sfm/ShareStore.java"
javac -encoding UTF-8 -Xlint:all -Werror -cp "$out" -d "$out" "$android/tool/ShareStoreTest.java"
java -cp "$out" com.syvoray.sfm.ShareStoreTest
