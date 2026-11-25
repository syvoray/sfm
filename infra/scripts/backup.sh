#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Back up PostgreSQL and the data volume while the running server and worker are stopped.
# The vector index is rebuilt by restore.sh. Keep .env or its SFM_SECRET_KEY separately.
set -euo pipefail
umask 077
# shellcheck source=lib.sh
. "$(dirname "$0")/lib.sh"

usage() {
  printf '%s\n' 'Usage: backup.sh [--dest DIR] [--keep N]' >&2
  exit 2
}

restart_services() {
  local status=0
  dc start "${services[@]}" >&2 || status=1
  restart_pending=0
  if [ "$status" -eq 0 ]; then
    log "service interrupted for $((SECONDS - stopped_at)) s"
  else
    log "ERROR: ${services[*]} did not start again after the backup. Fix: run prod.sh up"
  fi
  return "$status"
}

finish() {
  local status=$?
  trap - EXIT
  trap '' HUP INT TERM
  if [ "$restart_pending" -eq 1 ]; then
    restart_services || status=1
  fi
  if [ -n "$partial" ]; then
    rm -rf -- "${partial:?}" || status=1
  fi
  if [ -n "$backup_lock" ]; then
    rmdir -- "$backup_lock" || status=1
  fi
  exit "$status"
}

retain_backups() {
  local LC_ALL=C old count remove i
  local candidates=()
  [ "$keep" = 0 ] && return 0
  for old in "$dest"/sfm-backup-*; do
    [ "${old##*/}" != "${final##*/}" ] && [ -d "$old" ] && [ ! -L "$old" ] &&
      [ -f "$old/manifest" ] && [ ! -L "$old/manifest" ] || continue
    case "${old##*/}" in
      sfm-backup-[0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]T[0-9][0-9][0-9][0-9][0-9][0-9]Z)
        candidates+=("$old") ;;
    esac
  done
  count="${#candidates[@]}"
  # A limit with more digits than the count retains everything and avoids integer overflow.
  [ "${#keep}" -le "${#count}" ] || return 0
  remove=$((count - keep + 1))
  for ((i = 0; i < remove; i++)); do
    old="${candidates[i]}"
    rm -rf -- "${old:?}" || die "could not remove old backup $old. Fix: check its permissions"
  done
}

dest=''
keep=7
while [ "$#" -gt 0 ]; do
  case "$1" in
    --dest)
      [ "$#" -ge 2 ] || usage
      case "$2" in ''|--*) usage ;; esac
      dest="$2"
      shift 2 ;;
    --keep)
      [ "$#" -ge 2 ] || usage
      case "$2" in ''|*[!0-9]*) usage ;; esac
      keep="$2"
      shift 2 ;;
    *) usage ;;
  esac
done
# Bash treats a leading zero as an octal prefix in arithmetic expressions.
keep="${keep#"${keep%%[!0]*}"}"
keep="${keep:-0}"

require_env_file
dest="${dest:-${SFM_BACKUP_DIR:-$(env_value SFM_BACKUP_DIR)}}"
dest="${dest:-/var/backups/sfm}"
key_check="$(dc run --rm --no-deps -T preflight --key-check)" ||
  die "the environment check failed. Fix: run prod.sh check"
if ! LC_ALL=C grep -Eq '^[0-9a-f]{16}$' <<<"$key_check" ||
   [ "${#key_check}" -ne 16 ]; then
  die "the environment check failed. Fix: run prod.sh check"
fi

services=()
partial=''
backup_lock=''
restart_pending=0
trap finish EXIT
trap 'die "backup interrupted. Fix: run backup.sh again"' HUP INT TERM

acquire_backup_lock

dc up -d --wait postgres >&2 ||
  die "PostgreSQL did not start. Fix: see prod.sh logs postgres"
running="$(dc ps --status running --services)" ||
  die "could not list running services. Fix: run prod.sh ps"
if grep -qx server <<<"$running"; then
  services+=(server)
  version_line="$(dc exec -T server sfm version)" ||
    die "could not read the server version. Fix: run prod.sh exec server sfm version"
else
  version_line="$(dc run --rm --no-deps -T data-tool sfm version)" ||
    die "could not read the server version. Fix: check the configured SFM image"
fi
case "$version_line" in
  "sfm "*" ("*")") ;;
  *) version_line='' ;;
esac
sfm_version="${version_line#sfm }"
sfm_version="${sfm_version%% (*}"
semver_valid "$sfm_version" || die "could not read the server version. Fix: use a release image"
if grep -qx worker <<<"$running"; then
  services+=(worker)
fi

created_at="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
stamp="${created_at//[-:]/}"
final="$dest/sfm-backup-$stamp"
staging="$dest/.sfm-backup-$stamp.partial"
mkdir -p -- "$dest" || die "could not create $dest. Fix: check the destination permissions"
if [ -e "$final" ] || [ -L "$final" ]; then
  die "backup destination already exists at $final. Fix: run backup.sh again"
fi
mkdir -- "$staging" || die "could not reserve $staging. Fix: check the backup destination"
partial="$staging"
if [ -e "$final" ] || [ -L "$final" ]; then
  die "backup destination already exists at $final. Fix: run backup.sh again"
fi

if [ "${#services[@]}" -gt 0 ]; then
  stopped_at="$SECONDS"
  restart_pending=1
  dc stop "${services[@]}" >&2 || die "could not stop the running services. Fix: run prod.sh ps"
fi
dc exec -T postgres pg_dump -U sfm -d sfm --format=custom >"$partial/db.dump" ||
  die "pg_dump failed. Fix: see prod.sh logs postgres and check the destination"
[ -s "$partial/db.dump" ] || die "pg_dump wrote nothing. Fix: see prod.sh logs postgres"
dc run --rm --no-deps -T data-tool tar -C /var/lib/sfm -cf - . >"$partial/data.tar" ||
  die "archiving the data volume failed. Fix: check the data volume and destination"
[ -s "$partial/data.tar" ] ||
  die "archiving the data volume failed: tar wrote nothing. Fix: check the data volume"
status=0
if [ "$restart_pending" -eq 1 ]; then
  restart_services || status=1
fi

dump_bytes="$(file_bytes "$partial/db.dump")"
data_bytes="$(file_bytes "$partial/data.tar")"
printf '%s\n' format=1 "created_at=$created_at" "sfm_version=$sfm_version" \
  "project=$SFM_PROJECT" "key_check=$key_check" "db_dump_bytes=$dump_bytes" \
  "data_tar_bytes=$data_bytes" >"$partial/manifest"
for file in db.dump data.tar manifest; do
  hash="$(sha256_file "$partial/$file")"
  printf '%s  %s\n' "$hash" "$file"
done >"$partial/SHA256SUMS"
if [ -e "$final" ] || [ -L "$final" ]; then
  die "backup destination already exists at $final. Fix: run backup.sh again"
fi
mv -- "$partial" "$final" || die "could not publish backup at $final. Fix: check the destination"
partial=''
retain_backups
[ "$status" -eq 0 ] || exit "$status"
printf '%s\n' "$final"
