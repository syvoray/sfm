#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail
# shellcheck source=testlib.sh
. "$(dirname "$0")/testlib.sh"
# shellcheck source=../lib.sh
. "$scripts_dir/lib.sh"

backup="$scripts_dir/backup.sh"
backup_name=sfm-backup-20261125T010203Z

setup() {
  export SFM_ENV_FILE="$sandbox/t/.env" SFM_PROJECT=sfm-prod
  printf '%s\n' "SFM_VERSION=1.2.0" "COMPOSE_PROFILES=http,qdrant" >"$SFM_ENV_FILE"
  unset SFM_BACKUP_DIR
  use_docker_stub
  export RUNNING="${1-postgres server worker proxy-http}"
  docker_rules <<'EOF'
case "$args" in
  *"preflight --key-check"*) echo 0123456789abcdef; exit 0 ;;
  *"up -d --wait postgres"*) echo 'postgres running'; exit 0 ;;
  *"ps --status running --services"*)
    printf '%s\n' "$RUNNING" | tr ' ' '\n'; exit 0 ;;
  *"exec -T server sfm version"*) echo "sfm 1.2.0 (abc123def456)"; exit 0 ;;
  *"data-tool sfm version"*) echo "sfm 1.3.0-rc.2 (abc123def456)"; exit 0 ;;
  *" stop "*)
    [ ! -f "$DOCKER_STUB_DIR/stop-interrupted" ] || kill -TERM "$PPID"
    [ ! -f "$DOCKER_STUB_DIR/stop-fails" ]; exit $? ;;
  *"pg_dump"*)
    if [ -f "$DOCKER_STUB_DIR/dump-fails" ]; then printf 'partial dump'; exit 1; fi
    [ -f "$DOCKER_STUB_DIR/empty-dump" ] || printf 'PGDMP-fake-dump'
    exit 0 ;;
  *"data-tool tar -C /var/lib/sfm -cf - ."*)
    if [ -f "$DOCKER_STUB_DIR/tar-fails" ]; then printf 'partial archive'; exit 1; fi
    [ -f "$DOCKER_STUB_DIR/empty-tar" ] || printf 'TAR-fake-archive'
    exit 0 ;;
  *" start "*) [ ! -f "$DOCKER_STUB_DIR/start-fails" ]; exit $? ;;
esac
EOF
  cat >"$DOCKER_STUB_DIR/date" <<'EOF'
#!/usr/bin/env bash
case "$*" in
  '-u +%Y-%m-%dT%H:%M:%SZ') printf '%s\n' 2026-11-25T01:02:03Z ;;
  *) exec /bin/date "$@" ;;
esac
EOF
  chmod +x "$DOCKER_STUB_DIR/date"
  export PATH="$DOCKER_STUB_DIR:$PATH"
}

test_writes_a_complete_backup() {
  setup
  local dest="$sandbox/t/backup copies" dir file
  dir="$dest/$backup_name"
  bash "$backup" --dest "$dest" >"$sandbox/t/stdout" 2>"$sandbox/t/stderr" ||
    fail "backup failed: $(cat "$sandbox/t/stderr")"
  assert_eq "$(cat "$sandbox/t/stdout")" "$dir" "stdout contains only the backup path"
  assert_contains "$(cat "$sandbox/t/stderr")" "service interrupted for" "downtime log"
  assert_eq "$(cat "$dir/db.dump")" "PGDMP-fake-dump" "db.dump"
  assert_eq "$(cat "$dir/data.tar")" "TAR-fake-archive" "data.tar"
  assert_eq "$(cat "$dir/manifest")" "format=1
created_at=2026-11-25T01:02:03Z
sfm_version=1.2.0
project=sfm-prod
key_check=0123456789abcdef
db_dump_bytes=15
data_tar_bytes=16" "manifest"
  assert_eq "$(cat "$dir/SHA256SUMS")" "$(sha256_file "$dir/db.dump")  db.dump
$(sha256_file "$dir/data.tar")  data.tar
$(sha256_file "$dir/manifest")  manifest" "backup checksums"
  # Only the fixed permission field is inspected.
  # shellcheck disable=SC2012
  assert_eq "$(ls -ld "$dir" | cut -c1-10)" "drwx------" "backup directory mode"
  for file in db.dump data.tar manifest SHA256SUMS; do
    # shellcheck disable=SC2012
    assert_eq "$(ls -ld "$dir/$file" | cut -c1-10)" "-rw-------" "$file mode"
  done
  assert_eq "$(find "$dest" -name '*.partial')" "" "no partial directory left"
  [ ! -e "$SFM_ENV_FILE.backup-$SFM_PROJECT.lock" ] || fail "backup lock was left behind"
}

test_server_and_worker_are_stopped_while_dump_and_archive_run() {
  setup
  run_script "$backup" --dest "$sandbox/t/b"
  assert_eq "$code" 0 "exit code ($out)"
  assert_order "run --rm --no-deps -T preflight --key-check" "up -d --wait postgres"
  assert_order "up -d --wait postgres" "ps --status running --services"
  assert_order "ps --status running --services" "exec -T server sfm version"
  assert_order "exec -T server sfm version" "stop server worker"
  assert_order "stop server worker" "exec -T postgres pg_dump -U sfm -d sfm --format=custom"
  assert_order "pg_dump" "run --rm --no-deps -T data-tool tar -C /var/lib/sfm -cf - ."
  assert_order "data-tool tar" "start server worker"
}

test_only_services_that_were_running_are_restarted() {
  setup "postgres server"
  run_script "$backup" --dest "$sandbox/t/b"
  assert_eq "$code" 0 "exit code ($out)"
  assert_called "stop server"
  assert_called "start server"
  assert_not_called "stop server worker"
  assert_not_called "start server worker"
}

test_version_comes_from_the_data_tool_when_the_server_is_down() {
  setup "postgres proxy-http"
  run_script "$backup" --dest "$sandbox/t/b"
  assert_eq "$code" 0 "exit code ($out)"
  assert_called "run --rm --no-deps -T data-tool sfm version"
  assert_not_called "exec -T server sfm version"
  assert_not_called " stop "
  assert_not_called " start "
  assert_contains "$(cat "$sandbox/t/b/$backup_name/manifest")" \
    "sfm_version=1.3.0-rc.2" "data tool's version"
}

test_a_failed_dump_restarts_the_services_and_leaves_no_backup() {
  setup
  touch "$DOCKER_STUB_DIR/dump-fails"
  run_script "$backup" --dest "$sandbox/t/b"
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "pg_dump failed" "message"
  assert_called "start server worker"
  assert_not_called "data-tool tar"
  assert_eq "$(ls -A "$sandbox/t/b")" "" "nothing left in the destination"
  [ ! -e "$SFM_ENV_FILE.backup-$SFM_PROJECT.lock" ] || fail "backup lock was left behind"
}

test_partial_stop_failure_and_interruption_recover_the_services() {
  local problem
  for problem in stop-fails stop-interrupted; do
    setup
    touch "$DOCKER_STUB_DIR/$problem"
    run_script "$backup" --dest "$sandbox/t/b"
    assert_eq "$code" 1 "exit code ($problem)"
    assert_order "stop server worker" "start server worker"
    assert_not_called "pg_dump"
    assert_eq "$(ls -A "$sandbox/t/b")" "" "nothing left after $problem"
  done
}

test_tar_failure_and_empty_payloads_leave_no_backup() {
  local problem expected
  for problem in empty-dump tar-fails empty-tar; do
    setup
    touch "$DOCKER_STUB_DIR/$problem"
    run_script "$backup" --dest "$sandbox/t/b"
    case "$problem" in
      empty-dump) expected="pg_dump wrote nothing" ;;
      *) expected="archiving the data volume failed" ;;
    esac
    assert_eq "$code" 1 "exit code ($problem)"
    assert_contains "$out" "$expected" "message ($problem)"
    assert_called "start server worker"
    assert_eq "$(ls -A "$sandbox/t/b")" "" "nothing left after $problem"
  done
}

test_a_failed_restart_is_reported_and_the_backup_kept() {
  setup
  touch "$DOCKER_STUB_DIR/start-fails"
  run_script "$backup" --dest "$sandbox/t/b"
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "ERROR: server worker did not start again after the backup." "message"
  assert_contains "$out" "Fix: run prod.sh up" "operator can recover the services"
  assert_eq "$(ls -A "$sandbox/t/b")" "$backup_name" "backup kept"
  [ -s "$sandbox/t/b/$backup_name/SHA256SUMS" ] || fail "the backup must be complete"
}

test_same_second_never_overwrites_a_backup_or_an_inflight_copy() {
  setup
  local dest="$sandbox/t/b" path
  for path in "$dest/$backup_name" "$dest/.$backup_name.partial"; do
    mkdir -p "$path"
    printf 'previous data\n' >"$path/sentinel"
    run_script "$backup" --dest "$dest"
    assert_eq "$code" 1 "existing path must be refused ($path)"
    assert_eq "$(ls -A "$path")" "sentinel" "existing directory untouched"
    assert_eq "$(cat "$path/sentinel")" "previous data" "existing file untouched"
    assert_not_called " stop "
    mv "$path" "$path.kept"
  done
}

test_project_lock_prevents_a_second_backup_even_in_another_destination() {
  setup
  local lock="$SFM_ENV_FILE.backup-$SFM_PROJECT.lock"
  mkdir "$lock"
  run_script "$backup" --dest "$sandbox/t/different-destination"
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "$lock" "reported lock path"
  assert_not_called " up "
  assert_not_called " stop "
  [ -d "$lock" ] || fail "another backup's lock was changed"
}

test_retention_keeps_the_newest_and_ignores_other_files() {
  setup
  local dest="$sandbox/t/b" i dir
  mkdir -p "$dest/photos" "$dest/sfm-backup-notes" "$dest/sfm-backup-20260107T000000Z"
  ln -s "$dest/photos" "$dest/sfm-backup-20260106T000000Z"
  printf 'unrelated\n' >"$dest/photos/manifest"
  for i in 1 2 3 4 5; do
    dir="$dest/sfm-backup-2026010${i}T000000Z"
    mkdir -p "$dir"
    printf 'format=1\n' >"$dir/manifest"
  done
  run_script "$backup" --dest "$dest" --keep 03
  assert_eq "$code" 0 "exit code ($out)"
  assert_eq "$(ls -A "$dest")" "photos
sfm-backup-20260104T000000Z
sfm-backup-20260105T000000Z
sfm-backup-20260106T000000Z
sfm-backup-20260107T000000Z
$backup_name
sfm-backup-notes" "three eligible backups and unrelated entries remain"
}

test_retention_never_removes_the_new_backup_even_when_the_clock_moved_back() {
  setup
  local dest="$sandbox/t/b" newer="$sandbox/t/b/sfm-backup-20261126T010203Z"
  mkdir -p "$newer"
  printf 'format=1\n' >"$newer/manifest"
  run_script "$backup" --dest "$dest" --keep 1
  assert_eq "$code" 0 "exit code ($out)"
  assert_eq "$(ls -A "$dest")" "$backup_name" "the new backup survives"
}

test_keep_zero_disables_retention() {
  setup
  local dest="$sandbox/t/b" older="$sandbox/t/b/sfm-backup-20260101T000000Z"
  mkdir -p "$older"
  printf 'format=1\n' >"$older/manifest"
  run_script "$backup" --dest "$dest" --keep 0
  assert_eq "$code" 0 "exit code ($out)"
  [ -f "$older/manifest" ] || fail "--keep 0 removed an earlier backup"
}

test_destination_flag_then_environment_then_env_file() {
  setup
  printf '%s\n' "SFM_BACKUP_DIR=$sandbox/t/from-env-file" >>"$SFM_ENV_FILE"
  run_script "$backup"
  assert_eq "$code" 0 "exit code ($out)"
  assert_eq "$(printf '%s\n' "$out" | tail -n 1)" "$sandbox/t/from-env-file/$backup_name" \
    "destination in .env"
  export SFM_BACKUP_DIR="$sandbox/t/from-environment"
  run_script "$backup"
  assert_eq "$code" 0 "exit code ($out)"
  assert_eq "$(printf '%s\n' "$out" | tail -n 1)" "$SFM_BACKUP_DIR/$backup_name" \
    "exported destination"
  run_script "$backup" --dest "$sandbox/t/from-flag"
  assert_eq "$code" 0 "exit code ($out)"
  assert_eq "$(printf '%s\n' "$out" | tail -n 1)" "$sandbox/t/from-flag/$backup_name" \
    "destination flag"
}

test_a_failed_check_touches_nothing() {
  setup
  docker_rules <<'EOF'
case "$args" in *"preflight --key-check"*) exit 1 ;; esac
EOF
  run_script "$backup" --dest "$sandbox/t/b"
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "the environment check failed. Fix: run prod.sh check" "message"
  assert_not_called " up "
  assert_not_called " stop "
  [ ! -e "$sandbox/t/b" ] || fail "the destination was created after failed preflight"
}

test_rejects_bad_arguments() {
  setup
  local args
  for args in "--keep -1" "--keep x" "--frobnicate" "--dest" "--dest --keep"; do
    # shellcheck disable=SC2086
    run_script "$backup" $args
    assert_eq "$code" 2 "exit code for '$args'"
    assert_contains "$out" "Usage: backup.sh [--dest DIR] [--keep N]" "usage for '$args'"
  done
  assert_eq "$(calls)" "" "argument errors precede Docker calls"
}

run_tests
