#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Shared helpers for production scripts. Source this file with Bash 3.2 or later.

SFM_ROOT="${SFM_ROOT-$(CDPATH='' cd -- "$(dirname -- "${BASH_SOURCE[0]}")/../.." && pwd)}"
SFM_COMPOSE_FILE="${SFM_COMPOSE_FILE-$SFM_ROOT/infra/compose/prod/docker-compose.yml}"
SFM_ENV_FILE="${SFM_ENV_FILE-$SFM_ROOT/infra/compose/prod/.env}"
SFM_PROJECT="${SFM_PROJECT-sfm-prod}"

log() {
  printf 'sfm: %s\n' "$*" >&2
}

die() {
  log "error: $*"
  exit 1
}

require_env_file() {
  [ -f "$SFM_ENV_FILE" ] && return 0
  local example
  example="$(dirname -- "$SFM_ENV_FILE")/.env.example"
  die "$SFM_ENV_FILE not found. Fix: cp $example $SFM_ENV_FILE," \
    "fill it in and chmod 600 it (docs/hosting/install.md)"
}

dc() {
  docker compose -p "$SFM_PROJECT" -f "$SFM_COMPOSE_FILE" --env-file "$SFM_ENV_FILE" "$@"
}

acquire_backup_lock() {
  local path="$SFM_ENV_FILE.backup-$SFM_PROJECT.lock"
  if ! mkdir -- "$path" 2>/dev/null; then
    if [ -e "$path" ] || [ -L "$path" ]; then
      die "backup lock exists at $path. Fix: wait for the maintenance operation to finish," \
        "or remove the empty lock directory if the operation has ended"
    fi
    die "could not create backup lock $path. Fix: check the directory permissions"
  fi
  # The caller releases this lock in its EXIT trap.
  # shellcheck disable=SC2034
  backup_lock="$path"
}

env_value() {
  local value
  value="$(SFM_LIB_ENV_NAME="$1" awk '
    BEGIN { prefix = ENVIRON["SFM_LIB_ENV_NAME"] "=" }
    index($0, prefix) == 1 { value = substr($0, length(prefix) + 1) }
    END { print value }
  ' <"$SFM_ENV_FILE")" || return
  case "$value" in
    \"*\"|\'*\') value="${value:1:${#value}-2}" ;;
  esac
  printf '%s\n' "$value"
}

set_env_value() (
  local tmp
  tmp="$(mktemp -- "${SFM_ENV_FILE}.XXXXXX")" || return
  trap 'rm -f -- "$tmp"' EXIT
  # Read through ENVIRON so awk leaves literal backslashes in the replacement.
  SFM_LIB_ENV_NAME="$1" SFM_LIB_ENV_VALUE="$2" awk '
    BEGIN {
      prefix = ENVIRON["SFM_LIB_ENV_NAME"] "="
      replacement = prefix ENVIRON["SFM_LIB_ENV_VALUE"]
    }
    index($0, prefix) == 1 {
      if (!replaced) print replacement
      replaced = 1
      next
    }
    { print }
    END { if (!replaced) print replacement }
  ' <"$SFM_ENV_FILE" >"$tmp" &&
    cat -- "$tmp" >"$SFM_ENV_FILE"
)

sha256_file() {
  local checksum
  checksum="$(
    if command -v sha256sum >/dev/null 2>&1; then
      sha256sum
    else
      shasum -a 256
    fi <"$1"
  )" || return
  printf '%s\n' "${checksum%% *}"
}

file_bytes() {
  local bytes
  bytes="$(wc -c <"$1")" || return
  printf '%s\n' "${bytes//[[:space:]]/}"
}

semver_valid() {
  local number='(0|[1-9][0-9]*)' identifier
  identifier="($number|[0-9A-Za-z-]*[A-Za-z-][0-9A-Za-z-]*)"
  case "$1" in
    *$'\n'*) return 1 ;;
  esac
  LC_ALL=C grep -Eq "^$number\.$number\.$number(-$identifier(\.$identifier)*)?$" <<<"$1"
}

semver_cmp() {
  # Compare decimal strings by length and ASCII order to avoid integer limits.
  # Prefix both identifiers for string comparisons so awk never coerces them to numbers.
  LC_ALL=C awk -v left="${1%%+*}" -v right="${2%%+*}" '
    function compare(a, b, a_numeric, b_numeric) {
      if ("x" a == "x" b) return 0
      a_numeric = a ~ /^[0-9]+$/
      b_numeric = b ~ /^[0-9]+$/
      if (a_numeric != b_numeric) return a_numeric ? -1 : 1
      if (a_numeric && length(a) != length(b)) return length(a) < length(b) ? -1 : 1
      return ("x" a < "x" b) ? -1 : 1
    }
    BEGIN {
      # Only the first hyphen separates the core from the prerelease.
      sub(/-/, ".", left)
      sub(/-/, ".", right)
      left_count = split(left, left_parts, /\./)
      right_count = split(right, right_parts, /\./)
      for (i = 1; i <= left_count && i <= right_count; i++) {
        result = compare(left_parts[i], right_parts[i])
        if (result != 0) {
          print result
          exit
        }
      }
      if (left_count == 3 || right_count == 3)
        print (left_count == 3) - (right_count == 3)
      else
        print (left_count > right_count) - (left_count < right_count)
    }
  '
}
