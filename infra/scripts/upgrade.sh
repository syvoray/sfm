#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Check out the target release first so the Compose file and scripts match the new image.
set -euo pipefail

script_dir="$(dirname -- "${BASH_SOURCE[0]}")"
# shellcheck source=lib.sh
. "$script_dir/lib.sh"

usage() {
  echo 'Usage: upgrade.sh [--skip-backup] [--backup-dest DIR] VERSION' >&2
  exit 2
}

# A successful status can report zero applied migrations. Failed status is unknown, even if
# the command printed a partial result before failing.
migrations_applied() {
  local status
  status="$("$@" 2>/dev/null)" || return 0
  awk '/\tapplied$/ { count++ } END { print count + 0 }' <<<"$status"
}

installed_release_is_healthy() {
  local expected="$1" running services health service
  for service in server worker; do
    running="$(dc exec -T "$service" sfm version)" || return 1
    case "$running" in
      "sfm $expected "*) ;;
      *) return 1 ;;
    esac
  done
  services="$(dc config --services)" || return 1
  health="$(dc ps --status running --format '{{.Service}} {{.Health}}')" || return 1
  while IFS= read -r service; do
    case "$service" in preflight|data-tool) continue ;; esac
    grep -Fxq -- "$service healthy" <<<"$health" || return 1
  done <<<"$services"
}

version=''
backup_dest=''
skip_backup=false
while [ "$#" -gt 0 ]; do
  case "$1" in
    --skip-backup) skip_backup=true ;;
    --backup-dest)
      case "${2:-}" in ''|-*) usage ;; esac
      backup_dest="$2"
      shift
      ;;
    -*) usage ;;
    *)
      [ -z "$version" ] || usage
      semver_valid "$1" || usage
      version="$1"
      ;;
  esac
  shift
done
[ -n "$version" ] || usage

require_env_file
current="$(env_value SFM_VERSION)" ||
  die "could not read SFM_VERSION in $SFM_ENV_FILE. Fix: check the file permissions"
semver_valid "$current" || die "SFM_VERSION in $SFM_ENV_FILE must be an exact release number." \
  'Fix: set it to the installed release before upgrading'
case "$(semver_cmp "$version" "$current")" in
  -1) die "$version is older than $current. Downgrades are not supported;" \
    'to go back, restore the backup taken before the upgrade (docs/hosting/upgrade.md#rollback)' ;;
  0)
    SFM_VERSION="$current" installed_release_is_healthy "$version" ||
      die "SFM_VERSION=$version in $SFM_ENV_FILE. The stack is unhealthy or runs another release." \
        "Fix: check prod.sh ps and logs, then follow docs/hosting/upgrade.md#rollback"
    log "already at $version"
    exit 0 ;;
esac
notes="$SFM_ROOT/docs/releases/$version.md"
if [ ! -f "$notes" ]; then
  repo="$(printf '%q' "$SFM_ROOT")"
  die "the files in $SFM_ROOT are not those of release $version." \
    "Fix: git -C $repo fetch --tags && git -C $repo checkout v$version"
fi

# Use the installation's version for the backup, and the updated .env after switching releases.
unset SFM_VERSION
services="$(dc ps --status running --services)" ||
  die "could not list running services. Fix: run prod.sh ps"
before=''
if grep -qxF server <<<"$services"; then
  running="$(dc exec -T server sfm version)" ||
    die "could not verify the installed release. Fix: run prod.sh exec server sfm version"
  case "$running" in
    "sfm $current ("*")") ;;
    *) die "the running server is not release $current as configured in $SFM_ENV_FILE." \
      "Fix: reconcile the installed release with .env before upgrading" ;;
  esac
  before="$(migrations_applied dc exec -T server sfm migrate status)"
fi
SFM_VERSION="$version" dc pull >&2 || die "could not download release $version; nothing was changed"

backup=''
if "$skip_backup"; then
  log 'warning: no backup taken (--skip-backup)'
else
  set --
  if [ -n "$backup_dest" ]; then set -- --dest "$backup_dest"; fi
  backup_output="$(bash "$script_dir/backup.sh" "$@")" ||
    die 'the backup failed; nothing was changed in the environment file'
  backup="${backup_output##*$'\n'}"
  [ -n "$backup" ] || die 'the backup did not report a path. Fix: run backup.sh before upgrading'
fi

backup_lock=''
trap 'if [ -n "$backup_lock" ]; then rmdir -- "$backup_lock"; fi' EXIT
trap 'die "upgrade interrupted. Fix: check prod.sh ps and logs"' HUP INT TERM
acquire_backup_lock
# Another maintenance operation may have changed the configured release during the pull or backup.
observed_version="$(env_value SFM_VERSION)" ||
  die "could not re-read SFM_VERSION in $SFM_ENV_FILE. Fix: check the file permissions"
[ "$observed_version" = "$current" ] ||
  die "SFM_VERSION changed while preparing the upgrade. Fix: check prod.sh ps and retry"

set_env_value SFM_VERSION "$version" ||
  die "could not set SFM_VERSION in $SFM_ENV_FILE. Fix: restore SFM_VERSION=$current and retry"
if ! dc up -d --wait >&2; then
  after="$(migrations_applied dc run --rm --no-deps -T server migrate status)"
  failure="release $version did not become healthy"
  if [ -z "$before" ] || [ -z "$after" ]; then
    failure="$failure, and the database migration status could not be verified"
  elif [ "$before" = "$after" ]; then
    die "$failure, and no database migration was applied." \
      "To go back: set SFM_VERSION=$current in $SFM_ENV_FILE and run prod.sh up"
  else
    failure="$failure after migrating the database"
  fi
  if [ -n "$backup" ]; then
    die "$failure. To go back: set SFM_VERSION=$current in $SFM_ENV_FILE," \
      "then run restore.sh --replace $(printf '%q' "$backup")"
  fi
  die "$failure, and no backup was taken. See prod.sh logs server"
fi

running="$(dc exec -T server sfm version)" ||
  die "could not verify the running version of release $version. See prod.sh logs server"
case "$running" in
  "sfm $version "*) ;;
  *) die "the server reports '$running', not release $version" ;;
esac

log "upgraded from $current to $version"
if grep -qx 'Reindex required: yes' "$notes"; then
  log "release $version requires a reindex: start it in Admin > Index," \
    'which shows the estimated time and cost first'
fi
