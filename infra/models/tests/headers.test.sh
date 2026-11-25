#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
# shellcheck source=infra/models/tests/helpers.sh
. "$(dirname "$0")/helpers.sh"
# The repository's header check skips files without an extension and *.py; this one covers the
# whole kit. Markdown, host files other than the example and inventory records are exempt.

# versioned_files: every file git tracks or would track in the kit. What git ignores stays out: host
# files, inventories, and what an editor or Finder leaves behind (.DS_Store). Outside a git work tree
# (an export of the repository), the files on disk minus host files and inventories.
versioned_files() {
  if git -C "$KIT" rev-parse --is-inside-work-tree >/dev/null 2>&1; then
    (cd "$KIT" && git ls-files -co --exclude-standard) | sort
  else
    (cd "$KIT" && find . -type f ! -name '*.inventory' ! -path './hosts/*.env' ! -name .DS_Store -print) | sed 's|^\./||' | sort
    [ ! -f "$KIT/hosts/example.env" ] || echo hosts/example.env
  fi
}
kit_files() { versioned_files | grep -v '\.md$' || true; }

test_kit_files_carry_the_spdx_header() {
  local f
  for f in $(kit_files); do
    head -n 3 "$KIT/$f" | grep -q 'SPDX-License-Identifier: Apache-2.0' || fail "missing SPDX header: infra/models/$f"
  done
}

test_kit_commands_are_executable() {
  local f
  for f in $(cd "$KIT" && ls sfm-models scripts/*.sh scripts/*.py tests/*.sh 2>/dev/null); do
    [ -x "$KIT/$f" ] || fail "not executable: infra/models/$f (chmod +x)"
  done
}

test_versioned_files_name_no_private_address() {
  local f hit
  for f in $(versioned_files); do
    hit="$(grep -n -E '(^|[^0-9.])(10\.[0-9]{1,3}|172\.(1[6-9]|2[0-9]|3[01])|192\.168)\.[0-9]{1,3}\.[0-9]{1,3}([^0-9]|$)' "$KIT/$f" | head -n 1 || true)"
    [ -z "$hit" ] || fail "infra/models/$f:$hit (use 192.0.2.x or a host alias)"
  done
}

run_tests "$@"
