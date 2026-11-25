#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail
# shellcheck source=testlib.sh
. "$(dirname "$0")/testlib.sh"
# shellcheck source=../lib.sh
. "$scripts_dir/lib.sh"

test_semver_valid() {
  local v
  for v in 0.1.0 1.2.3 10.20.30 1.0.0-rc.1 1.0.0-alpha-2.x 1.0.0-0.01a.--; do
    semver_valid "$v" || fail "$v must be valid"
  done
  for v in "" latest v1.2.3 1.2 1.2.3.4 01.2.3 1.02.3 1.2.03 1.2.3- "1.2.3 " 1.2.3+build \
    1.2.3-rc.01 1.2.3-alpha..1 1.2.3-alpha. 1.2.3-alpha_1 1.2.3-é $'1.2.3\nlatest'; do
    if semver_valid "$v"; then fail "'$v' must be invalid"; fi
  done
}

test_semver_cmp_follows_semver_precedence() {
  # semver.org §11, lowest first.
  set -- 1.0.0-100 1.0.0-- 1.0.0-A 1.0.0-Z 1.0.0-alpha 1.0.0-alpha.1 1.0.0-alpha.beta \
    1.0.0-alpha-2 1.0.0-beta 1.0.0-beta.2 1.0.0-beta.11 1.0.0-beta.9007199254740992 \
    1.0.0-beta.9007199254740993 1.0.0-rc.1 1.0.0 1.0.9 1.0.10 1.9.0 1.10.0 2.0.0 \
    9.0.0 10.0.0 99999999999999999999.0.0 100000000000000000000.0.0
  local v prev=""
  for v in "$@"; do
    if [ -n "$prev" ]; then
      assert_eq "$(semver_cmp "$prev" "$v")" -1 "$prev < $v"
      assert_eq "$(semver_cmp "$v" "$prev")" 1 "$v > $prev"
    fi
    assert_eq "$(semver_cmp "$v" "$v")" 0 "$v = $v"
    prev="$v"
  done
  assert_eq "$(semver_cmp 1.0.0-rc.1+old 1.0.0-rc.1+new)" 0 "build metadata is ignored"
}

test_env_value_and_set_env_value() {
  # Use a literal dollar sign and backslashes to catch awk -v escape processing.
  # shellcheck disable=SC2016
  local value='a\name \t=$value'
  SFM_ENV_FILE="$sandbox/t/.env"
  printf '%s\n' '# comment' 'SFM_VERSION=1.0.0' 'SFM_SECRET_KEY=abc+/def==' 'QUOTED="1.2.3"' \
    "SINGLE='a value'" 'SFM_VERSION="1.0.1"' 'ANOTHER_SFM_VERSION=latest' >"$SFM_ENV_FILE"
  chmod 640 "$SFM_ENV_FILE"
  assert_eq "$(env_value SFM_VERSION)" 1.0.1 "last exact assignment"
  assert_eq "$(env_value SFM_SECRET_KEY)" 'abc+/def==' "value with = and /"
  assert_eq "$(env_value QUOTED)" 1.2.3 "quotes stripped"
  assert_eq "$(env_value SINGLE)" 'a value' "single quotes stripped"
  assert_eq "$(env_value MISSING)" "" "absent"
  set_env_value SFM_VERSION "$value"
  set_env_value SFM_NEW yes
  assert_eq "$(env_value SFM_VERSION)" "$value" "literal replacement"
  assert_eq "$(env_value SFM_NEW)" yes "appended"
  assert_eq "$(cat "$SFM_ENV_FILE")" \
    "$(printf '%s\n' '# comment' "SFM_VERSION=$value" 'SFM_SECRET_KEY=abc+/def==' \
      'QUOTED="1.2.3"' "SINGLE='a value'" 'ANOTHER_SFM_VERSION=latest' 'SFM_NEW=yes')" \
    "rewrites the first match, drops later matches, and keeps other lines"
  assert_eq "$(find "$SFM_ENV_FILE" -perm 640 -print)" "$SFM_ENV_FILE" "mode kept"
  assert_eq "$(ls -A "$sandbox/t")" ".env" "no temporary file left"
}

test_set_env_value_reports_failure_and_removes_its_temporary_file() {
  SFM_ENV_FILE="$sandbox/t/missing.env"
  if set_env_value SFM_VERSION 1.2.3 2>/dev/null; then
    fail "editing the missing file must fail"
  fi
  assert_eq "$(ls -A "$sandbox/t")" "" "no file left after a failed edit"
}

test_compose_defaults_and_overrides() {
  local out expected
  out="$(
    unset SFM_ROOT SFM_COMPOSE_FILE SFM_ENV_FILE SFM_PROJECT
    # shellcheck source=../lib.sh
    . "$scripts_dir/lib.sh"
    printf '%s\n' "$SFM_ROOT" "$SFM_COMPOSE_FILE" "$SFM_ENV_FILE" "$SFM_PROJECT"
  )"
  expected="$(printf '%s\n' "$repo_root" "$repo_root/infra/compose/prod/docker-compose.yml" \
    "$repo_root/infra/compose/prod/.env" sfm-prod)"
  assert_eq "$out" "$expected" "Compose defaults"

  use_docker_stub
  out="$(
    SFM_ROOT="$sandbox/t/other root"
    SFM_COMPOSE_FILE="$sandbox/t/other compose.yml"
    SFM_ENV_FILE="$sandbox/t/other env"
    SFM_PROJECT=other-project
    # shellcheck source=../lib.sh
    . "$scripts_dir/lib.sh"
    assert_eq "$SFM_ROOT" "$sandbox/t/other root" "root override"
    docker_rules <<'RULES'
printf '<%s>' "$@"
cat
exit 9
RULES
    local status=0
    dc exec server 'sfm version' <<<"stdin" || status=$?
    assert_eq "$status" 9 "docker exit status"
  )"
  expected="<compose><-p><other-project><-f><$sandbox/t/other compose.yml><--env-file>"
  expected+="<$sandbox/t/other env><exec><server><sfm version>stdin"
  assert_eq "$out" "$expected" "Compose arguments and stdin"
  assert_called "compose -p other-project -f $sandbox/t/other compose.yml"
}

test_require_env_file_explains_how_to_create_it() {
  local out expected code=0
  SFM_ENV_FILE="$sandbox/t/.env"
  out="$(require_env_file 2>&1)" || code=$?
  assert_eq "$code" 1 "missing .env exit status"
  expected="sfm: error: $SFM_ENV_FILE not found. Fix: cp $sandbox/t/.env.example $SFM_ENV_FILE,"
  expected+=" fill it in and chmod 600 it (docs/hosting/install.md)"
  assert_eq "$out" "$expected" "missing .env message"
  touch "$SFM_ENV_FILE"
  require_env_file
}

test_file_bytes_and_sha256_file() {
  local file="$sandbox/t/file with spaces"
  local digest=ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad
  printf '%s' abc >"$file"
  assert_eq "$(file_bytes "$file")" 3 "byte count with no final newline"
  assert_eq "$(sha256_file "$file")" "$digest" "lowercase checksum only"
  if command -v shasum >/dev/null 2>&1; then
    ln -s "$(command -v shasum)" "$sandbox/t/shasum"
    assert_eq "$(PATH="$sandbox/t" sha256_file "$file")" "$digest" "shasum fallback"
  fi
}

run_tests
