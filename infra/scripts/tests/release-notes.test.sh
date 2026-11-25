#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail
# shellcheck source=testlib.sh
. "$(dirname "$0")/testlib.sh"

notes="$scripts_dir/release-notes.sh"
digest="sha256:4f1c0a7e3b2d6c5a9e8f7061d2c3b4a5968778695a4b3c2d1e0f9a8b7c6d5e4f"

write_notes() { # body lines
  export SFM_RELEASES_DIR="$sandbox/t/releases"
  mkdir -p "$SFM_RELEASES_DIR"
  printf '%s\n' "$@" >"$SFM_RELEASES_DIR/1.3.0.md"
}

test_builds_the_release_notes() {
  write_notes "# SFM 1.3.0" "" "Reindex required: no" "" "## Changes" "- Faster thumbnails."
  run_script "$notes" 1.3.0 ghcr.io/syvoray/sfm-server "$digest"
  assert_eq "$code" 0 "exit code"
  assert_eq "$(printf '%s\n' "$out" | head -n 1)" "# SFM 1.3.0" "notes come first"
  assert_contains "$out" "- Faster thumbnails." "body"
  assert_contains "$out" "docker pull ghcr.io/syvoray/sfm-server:1.3.0" "pull command"
  assert_contains "$out" "Platforms: linux/amd64, linux/arm64. Digest: \`$digest\`" "digest"
  assert_contains "$out" "## Upgrading" "upgrade heading"
  assert_contains "$out" "check out tag v1.3.0, then run \`infra/scripts/upgrade.sh 1.3.0\`" \
    "upgrade"
}

test_check_accepts_a_valid_file_silently() {
  write_notes "# SFM 1.3.0" "Reindex required: yes"
  run_script "$notes" --check 1.3.0
  assert_eq "$code" 0 "exit code"
  assert_eq "$out" "" "output"
}

test_requires_the_file_and_one_reindex_line() {
  export SFM_RELEASES_DIR="$sandbox/t/none"
  run_script "$notes" --check 1.3.0
  assert_eq "$code" 1 "missing file"
  assert_contains "$out" "docs/releases/1.3.0.md is missing. Fix: write the release notes" "file"
  write_notes "# SFM 1.3.0" "- Reindex required: no"
  run_script "$notes" --check 1.3.0
  assert_eq "$code" 1 "missing line"
  assert_contains "$out" "must have exactly one 'Reindex required:' line (found 0)" "no line"
  write_notes "Reindex required: no" "Reindex required: yes"
  run_script "$notes" 1.3.0 ghcr.io/syvoray/sfm-server "$digest"
  assert_eq "$code" 1 "duplicate lines"
  assert_contains "$out" "(found 2)" "two lines"
  write_notes "Reindex required: maybe"
  run_script "$notes" --check 1.3.0
  assert_eq "$code" 1 "bad value"
  assert_contains "$out" "write 'Reindex required: yes' or 'Reindex required: no'" "value message"
  write_notes "Reindex required: yes "
  run_script "$notes" --check 1.3.0
  assert_eq "$code" 1 "trailing whitespace"
}

test_rejects_bad_versions_and_arguments() {
  write_notes "Reindex required: no"
  run_script "$notes" --check v1.3.0
  assert_eq "$code" 1 "tag instead of version"
  assert_contains "$out" "'v1.3.0' is not a release number such as 1.2.3 (tags are v1.2.3)" \
    "message"
  run_script "$notes" 1.3.0
  assert_eq "$code" 2 "missing image and digest"
  assert_contains "$out" "Usage: release-notes.sh --check VERSION" "usage"
  run_script "$notes" --check 1.3.0 extra
  assert_eq "$code" 2 "extra --check argument"
}

test_accepts_the_app_version_boundaries() {
  local version
  write_notes "Reindex required: no"
  for version in 0.0.0 209.99.999 0.0.0-rc.1 209.99.999-rc.98; do
    cp "$SFM_RELEASES_DIR/1.3.0.md" "$SFM_RELEASES_DIR/$version.md"
    run_script "$notes" --check "$version"
    assert_eq "$code" 0 "$version"
    assert_eq "$out" "" "output for $version"
  done
}

test_rejects_versions_the_apps_cannot_package() {
  local version
  write_notes "Reindex required: no"
  for version in 210.0.0 1.100.3 1.2.1000 01.2.3 1.02.3 1.2.03 1.2.3-rc 1.2.3-rc.0 \
    1.2.3-rc.01 1.2.3-rc.99 1.2.3-beta.1 1.2.3+build; do
    cp "$SFM_RELEASES_DIR/1.3.0.md" "$SFM_RELEASES_DIR/$version.md"
    run_script "$notes" --check "$version"
    assert_eq "$code" 1 "$version"
    assert_contains "$out" "is not a release number" "message for $version"
  done
}

run_tests
