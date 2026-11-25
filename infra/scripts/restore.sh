#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Restore an SFM backup and request a rebuild of the vector index.
# An external embedding provider receives the text chunks again when the index is rebuilt.
set -euo pipefail

# shellcheck source=lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

usage() {
  printf '%s\n' 'Usage: restore.sh [--replace] [--yes] [--no-reindex] BACKUP_DIR' >&2
  exit 2
}

damaged() {
  die "the backup is damaged: $1 does not match SHA256SUMS"
}

check_backup() {
  local file sum name actual seen=" "
  for file in db.dump data.tar manifest SHA256SUMS; do
    [ -f "$backup_dir/$file" ] ||
      die "$backup_dir is not a backup made by backup.sh: $file is missing"
    [ -r "$backup_dir/$file" ] ||
      die "cannot read $backup_dir/$file. Fix: check the backup's permissions"
  done

  while IFS=$' \t' read -r sum name || [ -n "$sum$name" ]; do
    case "$name" in
      db.dump|data.tar|manifest) ;;
      *) die "the backup is damaged: invalid entry in SHA256SUMS" ;;
    esac
    case "$seen" in
      *" $name "*) damaged "$name" ;;
    esac
    actual="$(sha256_file "$backup_dir/$name")" || damaged "$name"
    [ "$actual" = "$sum" ] || damaged "$name"
    seen+="$name "
  done <"$backup_dir/SHA256SUMS"

  for file in db.dump data.tar manifest; do
    case "$seen" in
      *" $file "*) ;;
      *) damaged "$file" ;;
    esac
  done
}

manifest() {
  sed -n "s/^$1=//p" <"$backup_dir/manifest" | tail -n 1
}

confirm_replacement() {
  local answer
  printf 'This deletes the database, the files and the vector index of the stack "%s".\n' \
    "$SFM_PROJECT" >&2
  printf 'Type the name of the stack to continue: ' >&2
  IFS= read -r answer && [ "$answer" = "$SFM_PROJECT" ] ||
    die "not confirmed; nothing was changed"
}

remove_data_volumes() {
  local volume names name volumes=""
  dc down || die "could not stop the stack. Fix: run prod.sh down before retrying"
  for volume in pgdata data qdrant; do
    names="$(docker volume ls -q --filter "label=com.docker.compose.project=$SFM_PROJECT" \
      --filter "label=com.docker.compose.volume=$volume")" ||
      die "could not list $volume volumes. Fix: check the Docker connection and retry"
    volumes+="$names"$'\n'
  done
  while IFS= read -r name; do
    [ -n "$name" ] || continue
    docker volume rm "$name" ||
      die "could not remove volume $name. Fix: stop containers using this volume and retry"
  done <<<"$volumes"
}

replace=false
yes=false
reindex=true
backup_dir=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --replace) replace=true ;;
    --yes) yes=true ;;
    --no-reindex) reindex=false ;;
    --)
      shift
      [ "$#" -eq 1 ] && [ -z "$backup_dir" ] || usage
      backup_dir="$1"
      break
      ;;
    -*) usage ;;
    *)
      [ -z "$backup_dir" ] || usage
      backup_dir="$1"
      ;;
  esac
  shift
done
[ -n "$backup_dir" ] || usage

check_backup
# Retention may unlink the source during confirmation or while Compose starts. Keep the
# verified payload files open until they have been streamed to the destination.
exec 3<"$backup_dir/db.dump" 4<"$backup_dir/data.tar" ||
  die "the backup payload is unavailable. Fix: check the backup files and retry"
format="$(manifest format)"
[ "$format" = 1 ] || die "unknown backup format '$format'; use the restore.sh of a newer release"

require_env_file
backup_lock=''
trap 'if [ -n "$backup_lock" ]; then rmdir -- "$backup_lock"; fi' EXIT
acquire_backup_lock

backup_version="$(manifest sfm_version)"
semver_valid "$backup_version" || die "the backup manifest has no valid SFM version"
SFM_VERSION="$(env_value SFM_VERSION)" ||
  die "could not read SFM_VERSION. Fix: check the permissions of $SFM_ENV_FILE"
semver_valid "$SFM_VERSION" ||
  die "invalid SFM_VERSION. Fix: set it to an exact release in $SFM_ENV_FILE"
# Compose gives exported variables precedence over --env-file. Use the release we checked.
export SFM_VERSION
version_order="$(semver_cmp "$SFM_VERSION" "$backup_version")"
if [ "$version_order" -lt 0 ]; then
  die "this backup was made by SFM $backup_version and $SFM_ENV_FILE runs $SFM_VERSION." \
    "Restoring into an older release is not supported." \
    "Fix: set SFM_VERSION=$backup_version (or newer) in $SFM_ENV_FILE"
fi

backup_key="$(manifest key_check)"
LC_ALL=C grep -Eq '^[0-9a-f]{16}$' <<<"$backup_key" ||
  die "the backup manifest has no valid key_check"
key="$(dc run --rm --no-deps -T preflight --key-check)" ||
  die "the environment check failed. Fix: run prod.sh check"
[ "$key" = "$backup_key" ] ||
  die "this backup was made with another SFM_SECRET_KEY, so the AI credentials in it could not" \
    "be read. Fix: put the key of the installation that made the backup in $SFM_ENV_FILE"

if $replace; then
  dc run --rm --no-deps -T preflight ||
    die "the environment check failed. Fix: run prod.sh check"
  if ! $yes; then
    confirm_replacement
  fi
  remove_data_volumes
fi

dc up -d --wait postgres ||
  die "PostgreSQL did not become healthy. Fix: see prod.sh logs postgres"
sql="SELECT count(*) FROM pg_catalog.pg_tables"
sql+=" WHERE schemaname NOT IN ('pg_catalog', 'information_schema')"
tables="$(dc exec -T postgres psql -U sfm -d sfm -tAc "$sql")" ||
  die "could not check whether the database is empty. Fix: see prod.sh logs postgres"
[ "$tables" = 0 ] ||
  die "the database of the stack \"$SFM_PROJECT\" is not empty." \
    "Fix: restore into a new installation, or use --replace"
files="$(dc run --rm --no-deps -T data-tool find /var/lib/sfm -mindepth 1 -maxdepth 1)" ||
  die "could not read the data volume. Fix: check its permissions and retry"
[ -z "$files" ] ||
  die "the data volume of the stack \"$SFM_PROJECT\" is not empty." \
    "Fix: restore into a new installation, or use --replace"

dc exec -T postgres pg_restore -U sfm -d sfm --no-owner --single-transaction \
  <&3 || die "pg_restore failed; the database was left empty"
exec 3<&-
dc run --rm --no-deps -T data-tool tar -C /var/lib/sfm -xpf - \
  <&4 || die "restoring the data volume failed"
exec 4<&-
dc up -d --wait ||
  die "the stack did not become healthy. Fix: see prod.sh logs server"

if $reindex; then
  dc exec -T server sfm admin reindex ||
    die "the backup was restored, but the reindex could not be requested." \
      "Fix: run prod.sh exec server sfm admin reindex"
else
  log "no reindex was requested. A worker rebuilds the index by itself only when its" \
    "collections are gone; otherwise start it in Admin > Index," \
    "or run prod.sh exec server sfm admin reindex"
fi
log "restored $backup_dir"
