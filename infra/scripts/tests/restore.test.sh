#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail
# shellcheck source=testlib.sh
. "$(dirname "$0")/testlib.sh"
# shellcheck source=../lib.sh
. "$scripts_dir/lib.sh"

restore="$scripts_dir/restore.sh"

write_checksums() {
  local file
  for file in db.dump data.tar manifest; do
    printf '%s  %s\n' "$(sha256_file "$1/$file")" "$file"
  done >"$1/SHA256SUMS"
}

# make_backup DIR VERSION KEY_CHECK writes what backup.sh would have written.
make_backup() {
  mkdir -p "$1"
  printf 'PGDMP-fake-dump' >"$1/db.dump"
  printf 'TAR-fake-archive' >"$1/data.tar"
  printf '%s\n' format=1 created_at=2026-11-22T03:30:00Z "sfm_version=$2" project=sfm-prod \
    "key_check=$3" db_dump_bytes=15 data_tar_bytes=16 >"$1/manifest"
  write_checksums "$1"
}

# setup VERSION: a .env running VERSION and fake docker rules for an empty stack whose key
# fingerprint is 0123456789abcdef.
setup() {
  export SFM_ENV_FILE="$sandbox/t/.env"
  export SFM_COMPOSE_FILE="$sandbox/t/compose.yml"
  export SFM_PROJECT=sfm-prod
  export SFM_TEST_BACKUP_DIR="$sandbox/t/backup"
  printf '%s\n' "SFM_VERSION=${1:-1.2.0}" "COMPOSE_PROFILES=http,qdrant" >"$SFM_ENV_FILE"
  use_docker_stub
  docker_rules <<'EOF'
case "$args" in
  *"preflight --key-check"*)
    if [ -d "$SFM_ENV_FILE.backup-$SFM_PROJECT.lock" ]; then
      touch "$DOCKER_STUB_DIR/locked-during-key-check"
    fi
    echo 0123456789abcdef
    exit 0 ;;
  *"-T preflight")
    [ ! -f "$DOCKER_STUB_DIR/check-fails" ] || exit 1
    exit 0 ;;
  *" down")
    if [ -f "$DOCKER_STUB_DIR/retention-at-down" ]; then
      mv "$SFM_TEST_BACKUP_DIR" "$SFM_TEST_BACKUP_DIR.retired"
    fi
    ;;
  *"exec -T postgres psql"*) [ -f "$DOCKER_STUB_DIR/db-has-tables" ] && echo 12 || echo 0; exit 0 ;;
  *"data-tool find /var/lib/sfm"*)
    [ ! -f "$DOCKER_STUB_DIR/files-exist" ] || echo /var/lib/sfm/blobs
    exit 0 ;;
  *"pg_restore"*)
    [ ! -f "$DOCKER_STUB_DIR/db-restore-fails" ] || exit 8
    [ "$(cat)" = "PGDMP-fake-dump" ] || exit 9
    printf '%s\n' "${SFM_VERSION:-}" >"$DOCKER_STUB_DIR/restore-version"
    exit 0 ;;
  *"data-tool tar -C /var/lib/sfm -xpf -"*)
    [ ! -f "$DOCKER_STUB_DIR/tar-fails" ] || exit 8
    [ "$(cat)" = "TAR-fake-archive" ] || exit 9
    exit 0 ;;
  *"volume ls -q"*"volume=pgdata"*) echo "${SFM_PROJECT}_pgdata" ;;
  *"volume ls -q"*"volume=data"*)
    [ ! -f "$DOCKER_STUB_DIR/volume-list-fails" ] || exit 8
    echo "${SFM_PROJECT}_data" ;;
  *"volume ls -q"*"volume=qdrant"*) echo "${SFM_PROJECT}_qdrant" ;;
  *"volume ls -q"*"volume=caddy_data"*) echo "${SFM_PROJECT}_caddy_data" ;;
  *"sfm admin reindex"*)
    [ ! -f "$DOCKER_STUB_DIR/reindex-fails" ] || exit 1
    echo "reindex requested; a worker starts it within 10 seconds"
    exit 0 ;;
esac
EOF
  make_backup "$sandbox/t/backup" 1.2.0 0123456789abcdef
}

test_keeps_verified_payloads_open_through_replacement() {
  setup
  touch "$DOCKER_STUB_DIR/retention-at-down"
  run_script "$restore" --replace --yes "$sandbox/t/backup"
  assert_eq "$code" 0 "restore can finish if retention drops the backup directory"
  assert_called "sfm admin reindex"
}

test_refuses_to_restore_while_a_backup_holds_the_lock() {
  setup
  mkdir "$SFM_ENV_FILE.backup-$SFM_PROJECT.lock"
  run_script "$restore" --replace --yes "$sandbox/t/backup"
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "backup lock exists" "existing backup lock"
  assert_eq "$(calls)" "" "another operation blocks even the Docker checks"
  [ -d "$SFM_ENV_FILE.backup-$SFM_PROJECT.lock" ] || fail "restore removed another process's lock"
}

test_refuses_to_replace_data_before_production_preflight_passes() {
  setup
  touch "$DOCKER_STUB_DIR/check-fails"
  run_script "$restore" --replace --yes "$sandbox/t/backup"
  assert_eq "$code" 1 "invalid target configuration"
  assert_contains "$out" "run prod.sh check" "fix"
  assert_not_called " down"
  assert_not_called "volume rm"
}

test_restores_into_an_empty_stack_then_reindexes() {
  setup
  local restore_cmd='exec -T postgres pg_restore -U sfm -d sfm --no-owner --single-transaction'
  local sql="SELECT count(*) FROM pg_catalog.pg_tables"
  sql+=" WHERE schemaname NOT IN ('pg_catalog', 'information_schema')"
  export SFM_VERSION=1.1.0
  run_script "$restore" "$sandbox/t/backup"
  assert_eq "$code" 0 "exit code"
  assert_eq "$(cat "$DOCKER_STUB_DIR/restore-version")" 1.2.0 "Compose image version from .env"
  assert_order "up -d --wait postgres" "exec -T postgres psql"
  assert_called "exec -T postgres psql -U sfm -d sfm -tAc $sql"
  assert_order "exec -T postgres psql" "$restore_cmd"
  assert_order "pg_restore" "run --rm --no-deps -T data-tool tar -C /var/lib/sfm -xpf -"
  assert_order "data-tool tar" "exec -T server sfm admin reindex"
  local stack_start
  stack_start="$(tail -n 2 "$DOCKER_STUB_DIR/calls.log" | head -n 1)"
  assert_eq "${stack_start#*"$SFM_ENV_FILE "}" "up -d --wait" \
    "the whole stack starts immediately before the reindex"
  assert_contains "$out" "reindex requested; a worker starts it within 10 seconds" "reindex result"
  assert_eq "$(tail -n 1 <<<"$out")" "sfm: restored $sandbox/t/backup" "final line"
}

test_refuses_a_damaged_backup_before_touching_docker() {
  setup
  printf 'X' >>"$sandbox/t/backup/data.tar"
  run_script "$restore" "$sandbox/t/backup"
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "the backup is damaged: data.tar does not match SHA256SUMS" "message"
  assert_eq "$(calls)" "" "docker calls"
  rm "$sandbox/t/backup/manifest"
  run_script "$restore" "$sandbox/t/backup"
  assert_contains "$out" "is not a backup made by backup.sh: manifest is missing" "missing file"
}

test_refuses_missing_duplicate_and_unknown_checksum_entries() {
  setup
  local dir="$sandbox/t/backup" sum
  sum="$(sha256_file "$dir/db.dump")"
  printf '%s  %s\n' "$sum" db.dump >"$dir/SHA256SUMS"
  run_script "$restore" --replace --yes "$dir"
  assert_eq "$code" 1 "missing checksums"
  assert_contains "$out" "data.tar does not match SHA256SUMS" "missing checksum message"
  assert_eq "$(calls)" "" "no Docker calls for an incomplete checksum list"

  write_checksums "$dir"
  printf '%s  %s\n' "$sum" db.dump >>"$dir/SHA256SUMS"
  run_script "$restore" "$dir"
  assert_eq "$code" 1 "duplicate checksum"
  assert_contains "$out" "db.dump does not match SHA256SUMS" "duplicate entry message"
  assert_eq "$(calls)" "" "no Docker calls for a duplicate checksum"

  write_checksums "$dir"
  printf '%s  %s\n' "$sum" ../.env >>"$dir/SHA256SUMS"
  run_script "$restore" "$dir"
  assert_eq "$code" 1 "unknown checksum entry"
  assert_contains "$out" "invalid entry in SHA256SUMS" "unknown entry message"
  assert_eq "$(calls)" "" "no Docker calls for an unknown checksum entry"
}

test_refuses_unknown_manifest_format_before_docker() {
  setup
  local dir="$sandbox/t/backup"
  printf '%s\n' format=2 >>"$dir/manifest"
  write_checksums "$dir"
  run_script "$restore" "$dir"
  assert_eq "$code" 1 "unknown version"
  assert_contains "$out" "unknown backup format '2'" "unknown format message"
  assert_eq "$(calls)" "" "no Docker calls for an unknown backup format"
}

test_refuses_another_master_key() {
  setup
  make_backup "$sandbox/t/backup" 1.2.0 fedcba9876543210
  run_script "$restore" "$sandbox/t/backup"
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "this backup was made with another SFM_SECRET_KEY" "message"
  assert_not_called "pg_restore"
}

test_refuses_to_restore_into_an_older_release() {
  setup 1.1.0
  run_script "$restore" "$sandbox/t/backup"
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "this backup was made by SFM 1.2.0 and $SFM_ENV_FILE runs 1.1.0." \
    "version mismatch"
  assert_contains "$out" "Fix: set SFM_VERSION=1.2.0 (or newer) in $SFM_ENV_FILE" "version fix"
  assert_eq "$(calls)" "" "an older release is refused before Docker"
  setup 1.3.0
  run_script "$restore" "$sandbox/t/backup"
  assert_eq "$code" 0 "a newer release migrates the restored database"
}

test_refuses_a_stack_that_has_data() {
  setup
  touch "$DOCKER_STUB_DIR/db-has-tables"
  run_script "$restore" "$sandbox/t/backup"
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" 'the database of the stack "sfm-prod" is not empty.' "database"
  assert_contains "$out" "Fix: restore into a new installation, or use --replace" "database fix"
  assert_not_called "pg_restore"
  setup
  touch "$DOCKER_STUB_DIR/files-exist"
  run_script "$restore" "$sandbox/t/backup"
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "the data volume of the stack \"sfm-prod\" is not empty" "files"
  assert_not_called "pg_restore"
}

test_replace_asks_and_keeps_the_proxy_certificates() {
  setup
  set +e
  out="$(printf 'nope\n' | bash "$restore" --replace "$sandbox/t/backup" 2>&1)"
  code=$?
  set -e
  assert_eq "$code" 1 "wrong answer"
  assert_contains "$out" "not confirmed; nothing was changed" "message"
  assert_not_called " down"
  assert_not_called "volume rm"
  [ -f "$DOCKER_STUB_DIR/locked-during-key-check" ] || fail "key was checked before locking"
  [ ! -e "$SFM_ENV_FILE.backup-$SFM_PROJECT.lock" ] || fail "refusal left the lock in place"
  set +e
  out="$(printf 'sfm-prod\n' | bash "$restore" --replace "$sandbox/t/backup" 2>&1)"
  code=$?
  set -e
  assert_eq "$code" 0 "confirmed"
  assert_order "down" "volume rm sfm-prod_pgdata"
  assert_not_called " down --volumes"
  assert_not_called " down -v"
  local volume list_cmd="volume ls -q --filter label=com.docker.compose.project=sfm-prod"
  for volume in pgdata data qdrant; do
    assert_called "$list_cmd --filter label=com.docker.compose.volume=$volume"
  done
  assert_called "volume rm sfm-prod_data"
  assert_called "volume rm sfm-prod_qdrant"
  assert_not_called "caddy"
  assert_order "volume rm sfm-prod_qdrant" "pg_restore"
}

test_replace_with_yes_does_not_ask() {
  setup
  export SFM_PROJECT=sfm-other
  set +e
  out="$(bash "$restore" --replace --yes "$sandbox/t/backup" 2>&1 </dev/null)"
  code=$?
  set -e
  assert_eq "$code" 0 "exit code"
  assert_not_contains "$out" "Type the name of the stack" "prompt"
  assert_called "compose -p sfm-other"
  assert_called "volume ls -q --filter label=com.docker.compose.project=sfm-other"
  assert_called "volume rm sfm-other_pgdata"
}

test_no_reindex_and_a_failed_reindex() {
  setup
  run_script "$restore" --no-reindex "$sandbox/t/backup"
  assert_eq "$code" 0 "exit code"
  assert_not_called "sfm admin reindex"
  assert_contains "$out" "no reindex was requested." "reindex skipped"
  assert_contains "$out" "only when its collections are gone" "reindex hint"
  setup
  touch "$DOCKER_STUB_DIR/reindex-fails"
  run_script "$restore" "$sandbox/t/backup"
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "the backup was restored, but the reindex could not be requested." \
    "failure message"
  assert_contains "$out" "Fix: run prod.sh exec server sfm admin reindex" "retry command"
}

test_does_not_extract_files_after_a_failed_database_restore() {
  setup
  touch "$DOCKER_STUB_DIR/db-restore-fails"
  run_script "$restore" "$sandbox/t/backup"
  assert_eq "$code" 1 "database restore fails"
  assert_contains "$out" "pg_restore failed; the database was left empty" "failure message"
  assert_not_called "data-tool tar"
  assert_not_called "sfm admin reindex"
}

test_does_not_start_services_after_a_failed_file_restore() {
  setup
  touch "$DOCKER_STUB_DIR/tar-fails"
  run_script "$restore" "$sandbox/t/backup"
  assert_eq "$code" 1 "file restore fails"
  assert_contains "$out" "restoring the data volume failed" "failure message"
  assert_contains "$(tail -n 1 "$DOCKER_STUB_DIR/calls.log")" "data-tool tar" "last Docker call"
}

test_does_not_remove_any_volumes_if_listing_fails() {
  setup
  touch "$DOCKER_STUB_DIR/volume-list-fails"
  run_script "$restore" --replace --yes "$sandbox/t/backup"
  assert_eq "$code" 1 "volume listing fails"
  assert_contains "$out" "could not list data volumes" "failure message"
  assert_not_called "volume rm"
}

test_usage() {
  setup
  run_script "$restore"
  assert_eq "$code" 2 "no directory"
  assert_contains "$out" "Usage: restore.sh [--replace] [--yes] [--no-reindex] BACKUP_DIR" "usage"
  run_script "$restore" --force "$sandbox/t/backup"
  assert_eq "$code" 2 "unknown option"
}

run_tests
