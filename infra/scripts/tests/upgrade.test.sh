#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail
# shellcheck source=testlib.sh
. "$(dirname "$0")/testlib.sh"
# shellcheck source=../lib.sh
. "$scripts_dir/lib.sh"

upgrade="$scripts_dir/upgrade.sh"

# Start from an installation running 1.2.0 with 3 migrations applied and 1.3.0 checked out.
setup() {
  export SFM_ROOT="$sandbox/t/root" SFM_ENV_FILE="$sandbox/t/.env"
  export SFM_BACKUP_DIR="$sandbox/t/backups" SFM_PROJECT=sfm-prod
  unset SFM_VERSION
  mkdir -p "$SFM_ROOT/docs/releases"
  printf '%s\n' '# SFM 1.3.0' '' 'Reindex required: no' >"$SFM_ROOT/docs/releases/1.3.0.md"
  printf '%s\n' 'SFM_VERSION=1.2.0' 'COMPOSE_PROFILES=http,qdrant' >"$SFM_ENV_FILE"
  chmod 600 "$SFM_ENV_FILE"
  use_docker_stub
  echo 'sfm 1.2.0 (abc123)' >"$DOCKER_STUB_DIR/version"
  printf '3\n' >"$DOCKER_STUB_DIR/before"
  printf '3\n' >"$DOCKER_STUB_DIR/after"
  docker_rules <<'EOF'
effective_version() {
  printf '%s\n' "${SFM_VERSION-$(sed -n 's/^SFM_VERSION=//p' "$SFM_ENV_FILE" | tail -n 1)}"
}
migrations() {
  local i count
  count="$(cat "$DOCKER_STUB_DIR/$1")"
  for ((i = 1; i <= count; i++)); do
    printf '%s\t0000%s_m.sql\tapplied\n' "$i" "$i"
  done
  printf '9\t00009_new.sql\tpending\n'
  [ ! -f "$DOCKER_STUB_DIR/$1-fails" ]
}
case "$args" in
  *"exec -T server sfm migrate status") migrations before; exit $? ;;
  *"run --rm --no-deps -T server migrate status") migrations after; exit $? ;;
  *" pull")
    effective_version >"$DOCKER_STUB_DIR/pulled"
    if [ -f "$DOCKER_STUB_DIR/change-version-during-pull" ]; then
      printf '%s\n' 'SFM_VERSION=1.4.0' 'COMPOSE_PROFILES=http,qdrant' >"$SFM_ENV_FILE"
    fi
    [ ! -f "$DOCKER_STUB_DIR/pull-fails" ]; exit $? ;;
  *"preflight --key-check"*)
    effective_version >"$DOCKER_STUB_DIR/backed-up-version"
    echo 0123456789abcdef; exit 0 ;;
  *"ps --status running --services"*)
    [ ! -f "$DOCKER_STUB_DIR/ps-fails" ] || exit 1
    printf '%s\n' postgres
    [ -f "$DOCKER_STUB_DIR/server-stopped" ] || printf '%s\n' server worker
    exit 0 ;;
  *"config --services")
    printf '%s\n' preflight postgres tika qdrant server worker proxy-http; exit 0 ;;
  *"ps --status running --format {{.Service}} {{.Health}}")
    for service in postgres tika qdrant server worker proxy-http; do
      [ ! -f "$DOCKER_STUB_DIR/missing-$service" ] || continue
      health=healthy
      [ ! -f "$DOCKER_STUB_DIR/unhealthy-$service" ] || health=unhealthy
      printf '%s %s\n' "$service" "$health"
    done
    exit 0 ;;
  *"exec -T worker sfm version")
    if [ -f "$DOCKER_STUB_DIR/worker-version" ]; then
      cat "$DOCKER_STUB_DIR/worker-version"
    else
      cat "$DOCKER_STUB_DIR/version"
    fi
    exit 0 ;;
  *"sfm version"*)
    if [ -f "$DOCKER_STUB_DIR/up-version" ] && [ -d "$SFM_ENV_FILE.backup-$SFM_PROJECT.lock" ]; then
      touch "$DOCKER_STUB_DIR/locked-during-version-check"
    fi
    if [ -f "$DOCKER_STUB_DIR/up-version-fails" ] && [ -f "$DOCKER_STUB_DIR/up-version" ]; then
      exit 1
    fi
    cat "$DOCKER_STUB_DIR/version"; exit 0 ;;
  *"pg_dump"*)
    [ ! -f "$DOCKER_STUB_DIR/dump-fails" ] || exit 1
    printf 'PGDMP'; exit 0 ;;
  *"data-tool tar"*) printf 'TAR'; exit 0 ;;
  *" up -d --wait")
    if [ -d "$SFM_ENV_FILE.backup-$SFM_PROJECT.lock" ]; then
      touch "$DOCKER_STUB_DIR/locked-during-startup"
    fi
    effective_version >"$DOCKER_STUB_DIR/up-version"
    [ ! -f "$DOCKER_STUB_DIR/up-fails" ] || exit 1
    if [ -f "$DOCKER_STUB_DIR/wrong-version" ]; then
      cp "$DOCKER_STUB_DIR/wrong-version" "$DOCKER_STUB_DIR/version"
    else
      printf 'sfm %s (def456)\n' "$(effective_version)" >"$DOCKER_STUB_DIR/version"
    fi
    exit 0 ;;
esac
EOF
}

test_upgrades_with_a_backup_first() {
  setup
  SFM_VERSION=1.2.0 run_script "$upgrade" 1.3.0
  assert_eq "$code" 0 "exit code"
  assert_eq "$(env_value SFM_VERSION)" 1.3.0 "SFM_VERSION in .env"
  assert_eq "$(cat "$DOCKER_STUB_DIR/pulled")" 1.3.0 "images of the new release were pulled"
  assert_eq "$(cat "$DOCKER_STUB_DIR/backed-up-version")" 1.2.0 "backup uses old version"
  assert_eq "$(cat "$DOCKER_STUB_DIR/up-version")" 1.3.0 "startup uses the new .env version"
  assert_order "exec -T server sfm migrate status" " pull"
  assert_order " pull" "pg_dump"
  assert_order "pg_dump" "start server worker"
  local up_line
  up_line="$(awk '/ up -d --wait$/ { print NR }' "$DOCKER_STUB_DIR/calls.log")"
  [ "$up_line" -gt "$(call_line 'start server worker')" ] || fail 'upgrade started before backup'
  assert_contains "$out" 'upgraded from 1.2.0 to 1.3.0' "message"
  [ -n "$(find "$SFM_BACKUP_DIR" -maxdepth 1 -name 'sfm-backup-*')" ] || fail 'no backup'
  [ -f "$DOCKER_STUB_DIR/locked-during-startup" ] || fail 'startup must hold the backup lock'
  [ -f "$DOCKER_STUB_DIR/locked-during-version-check" ] || fail 'version check must hold the lock'
  [ ! -e "$SFM_ENV_FILE.backup-$SFM_PROJECT.lock" ] || fail 'successful upgrade left the lock'
  assert_eq "$(stat -c '%a' "$SFM_ENV_FILE" 2>/dev/null || stat -f '%Lp' "$SFM_ENV_FILE")" 600 \
    '.env keeps its mode'
}

test_rejects_bad_and_older_versions() {
  setup
  run_script "$upgrade" latest
  assert_eq "$code" 2 "not a version"
  assert_contains "$out" 'Usage: upgrade.sh [--skip-backup] [--backup-dest DIR] VERSION' "usage"
  run_script "$upgrade" --backup-dest --skip-backup 1.3.0
  assert_eq "$code" 2 "missing backup destination"
  run_script "$upgrade" 1.3.0 1.3.1
  assert_eq "$code" 2 "extra version"
  run_script "$upgrade" 1.1.0
  assert_eq "$code" 1 "older"
  assert_contains "$out" 'Downgrades are not supported' "older message"
  assert_eq "$(calls)" '' "no Docker calls"
}

test_same_version_succeeds_only_for_a_healthy_stack() {
  setup
  run_script "$upgrade" 1.2.0
  assert_eq "$code" 0 "same version healthy ($out)"
  assert_contains "$out" 'already at 1.2.0' "same message"
  assert_called 'exec -T server sfm version'
  assert_called 'ps --status running --format'

  touch "$DOCKER_STUB_DIR/unhealthy-worker"
  run_script "$upgrade" 1.2.0
  assert_eq "$code" 1 "matching version with an unhealthy worker"
  assert_not_contains "$out" 'already at' "an unhealthy stack does not count as upgraded"
  mv "$DOCKER_STUB_DIR/unhealthy-worker" "$DOCKER_STUB_DIR/previous-state"

  touch "$DOCKER_STUB_DIR/missing-proxy-http"
  run_script "$upgrade" 1.2.0
  assert_eq "$code" 1 "matching version with a missing proxy"
  assert_contains "$out" 'prod.sh ps' "message points to stack diagnostics"
  assert_not_called ' pull'
  assert_not_called ' up '
}

test_retry_of_a_failed_upgrade_reports_the_incomplete_stack() {
  setup
  touch "$DOCKER_STUB_DIR/up-fails"
  run_script "$upgrade" --skip-backup 1.3.0
  assert_eq "$code" 1 "first attempt failed"
  assert_eq "$(env_value SFM_VERSION)" 1.3.0 "failed upgrade saved the target version"
  run_script "$upgrade" 1.3.0
  assert_eq "$code" 1 "retry with a mismatched live version"
  assert_contains "$out" "SFM_VERSION=1.3.0" "message identifies .env version"
  assert_contains "$out" "docs/hosting/upgrade.md#rollback" "message points to recovery"
  assert_not_contains "$out" 'already at' "a stale live version does not count as upgraded"
}

test_same_version_requires_the_worker_to_run_that_release() {
  setup
  printf 'sfm 1.1.0 (abc000)\n' >"$DOCKER_STUB_DIR/worker-version"
  run_script "$upgrade" 1.2.0
  assert_eq "$code" 1 "same version with a healthy worker running an older release"
  assert_not_contains "$out" 'already at' "a stale worker does not count as upgraded"
}

test_rejects_an_invalid_installed_version() {
  setup
  local invalid
  for invalid in latest 0.1; do
    set_env_value SFM_VERSION "$invalid"
    run_script "$upgrade" 1.3.0
    assert_eq "$code" 1 "invalid installed version $invalid"
    assert_contains "$out" "SFM_VERSION in $SFM_ENV_FILE" "message"
    assert_eq "$(calls)" '' "no Docker calls"
  done
}

test_requires_the_files_of_the_new_release() {
  setup
  rm "$SFM_ROOT/docs/releases/1.3.0.md"
  run_script "$upgrade" 1.3.0
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" 'are not those of release 1.3.0. Fix:' "message"
  assert_contains "$out" "git -C $SFM_ROOT checkout v1.3.0" "checkout command"
  assert_eq "$(env_value SFM_VERSION)" 1.2.0 "unchanged"
  assert_eq "$(calls)" '' "no Docker calls"
}

test_a_failed_download_changes_nothing() {
  setup
  touch "$DOCKER_STUB_DIR/pull-fails"
  run_script "$upgrade" 1.3.0
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" 'could not download release 1.3.0; nothing was changed' "message"
  assert_eq "$(env_value SFM_VERSION)" 1.2.0 "unchanged"
  assert_not_called 'pg_dump'
  assert_not_called 'up -d --wait'
}

test_refuses_an_upgrade_when_the_running_release_disagrees_with_env() {
  setup
  printf 'sfm 1.1.0 (abc123)\n' >"$DOCKER_STUB_DIR/version"
  run_script "$upgrade" 1.3.0
  assert_eq "$code" 1 "mismatch exit code"
  assert_contains "$out" "the running server is not release 1.2.0" "mismatch diagnostic"
  assert_eq "$(env_value SFM_VERSION)" 1.2.0 "version unchanged"
  assert_not_called " pull"
  assert_not_called "pg_dump"
  assert_not_called " up "
}

test_can_upgrade_when_the_server_is_stopped() {
  setup
  touch "$DOCKER_STUB_DIR/server-stopped"
  run_script "$upgrade" 1.3.0
  assert_eq "$code" 0 "upgrade succeeds ($out)"
  assert_eq "$(env_value SFM_VERSION)" 1.3.0 "new version configured"
  assert_called "data-tool sfm version"
  assert_not_called "exec -T server sfm migrate status"
}

test_refuses_an_upgrade_when_the_running_services_cannot_be_verified() {
  setup
  touch "$DOCKER_STUB_DIR/ps-fails"
  run_script "$upgrade" --skip-backup 1.3.0
  assert_eq "$code" 1 "Compose ps failure"
  assert_contains "$out" "could not list running services" "ps diagnostic"
  assert_eq "$(env_value SFM_VERSION)" 1.2.0 "version unchanged"
  assert_not_called " pull"
}

test_a_failed_backup_does_not_switch_releases() {
  setup
  touch "$DOCKER_STUB_DIR/dump-fails"
  run_script "$upgrade" 1.3.0
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" 'the backup failed' "message"
  assert_eq "$(env_value SFM_VERSION)" 1.2.0 "unchanged"
  assert_called 'start server worker'
  [ ! -f "$DOCKER_STUB_DIR/up-version" ] || fail 'the new release started after a failed backup'
}

test_a_held_lock_refuses_the_version_switch_even_with_skip_backup() {
  setup
  local lock="$SFM_ENV_FILE.backup-$SFM_PROJECT.lock"
  mkdir "$lock"
  run_script "$upgrade" --skip-backup 1.3.0
  assert_eq "$code" 1 "upgrade refused while the lock is held"
  assert_eq "$(env_value SFM_VERSION)" 1.2.0 "unchanged"
  assert_contains "$out" "$lock" "message reports the lock"
  assert_not_called ' up '
  [ -d "$lock" ] || fail "the upgrade removed another process's lock"
}

test_a_concurrent_version_change_aborts_the_switch() {
  setup
  touch "$DOCKER_STUB_DIR/change-version-during-pull"
  run_script "$upgrade" --skip-backup 1.3.0
  assert_eq "$code" 1 "upgrade refused after a version change"
  assert_eq "$(env_value SFM_VERSION)" 1.4.0 "concurrent release was preserved"
  assert_contains "$out" "SFM_VERSION changed" "message reports the version change"
  assert_not_called ' up '
  [ ! -e "$SFM_ENV_FILE.backup-$SFM_PROJECT.lock" ] || fail 'aborted upgrade left the lock'
}

test_failed_start_without_migrations_points_to_a_version_rollback() {
  setup
  touch "$DOCKER_STUB_DIR/up-fails"
  printf '0\n' >"$DOCKER_STUB_DIR/before"
  printf '0\n' >"$DOCKER_STUB_DIR/after"
  run_script "$upgrade" --skip-backup 1.3.0
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" 'no database migration was applied. To go back:' "rollback"
  assert_contains "$out" "set SFM_VERSION=1.2.0 in $SFM_ENV_FILE and run prod.sh up" "command"
  assert_eq "$(env_value SFM_VERSION)" 1.3.0 "the operator controls rollback"
  assert_order ' up -d --wait' 'run --rm --no-deps -T server migrate status'
  [ ! -e "$SFM_ENV_FILE.backup-$SFM_PROJECT.lock" ] || fail 'failed startup left the lock'
}

test_failed_start_after_migrations_points_to_the_backup() {
  setup
  touch "$DOCKER_STUB_DIR/up-fails"
  echo 5 >"$DOCKER_STUB_DIR/after"
  local backup dest
  dest="$sandbox/t/second destination"
  run_script "$upgrade" --backup-dest "$dest" 1.3.0
  assert_eq "$code" 1 "exit code"
  [ -d "$dest" ] || fail 'not backed up in the requested directory'
  backup="$(find "$dest" -maxdepth 1 -name 'sfm-backup-*')"
  [ -d "$backup" ] || fail 'no backup'
  assert_contains "$out" 'after migrating the database. To go back:' "rollback"
  assert_contains "$out" "set SFM_VERSION=1.2.0 in $SFM_ENV_FILE" "old version"
  assert_contains "$out" "restore.sh --replace $(printf '%q' "$backup")" "restore command"
}

test_failed_migration_checks_do_not_qualify_for_a_version_rollback() {
  setup
  touch "$DOCKER_STUB_DIR/up-fails" "$DOCKER_STUB_DIR/before-fails" "$DOCKER_STUB_DIR/after-fails"
  run_script "$upgrade" 1.3.0
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" 'database migration status could not be verified' "message"
  assert_contains "$out" "restore.sh --replace $SFM_BACKUP_DIR/sfm-backup-" "restore command"
  assert_not_contains "$out" 'no database migration was applied' "unsafe rollback"
}

test_one_failed_migration_check_is_enough_to_require_caution() {
  local check
  for check in before after; do
    setup
    touch "$DOCKER_STUB_DIR/up-fails" "$DOCKER_STUB_DIR/$check-fails"
    run_script "$upgrade" --skip-backup 1.3.0
    assert_eq "$code" 1 "exit code"
    assert_contains "$out" 'database migration status could not be verified' "$check check failed"
    assert_contains "$out" 'See prod.sh logs server' "command"
  done
}

test_failed_start_after_migrations_with_no_backup_points_to_logs() {
  setup
  touch "$DOCKER_STUB_DIR/up-fails"
  echo 5 >"$DOCKER_STUB_DIR/after"
  run_script "$upgrade" --skip-backup 1.3.0
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" 'after migrating the database, and no backup was taken.' "message"
  assert_contains "$out" 'See prod.sh logs server' "command"
}

test_reports_a_required_reindex() {
  setup
  printf '%s\n' '# SFM 1.3.0' '' 'Reindex required: yes' >"$SFM_ROOT/docs/releases/1.3.0.md"
  run_script "$upgrade" --skip-backup 1.3.0
  assert_eq "$code" 0 "exit code"
  assert_contains "$out" 'release 1.3.0 requires a reindex: start it in Admin > Index' "notice"
  assert_not_called 'sfm admin reindex'
}

test_skip_backup() {
  setup
  run_script "$upgrade" --skip-backup 1.3.0
  assert_eq "$code" 0 "exit code"
  assert_contains "$out" 'warning: no backup taken (--skip-backup)' "warning"
  assert_not_contains "$out" 'requires a reindex' "reindex notice would be incorrect"
  assert_not_called 'pg_dump'
}

test_rejects_a_different_running_release() {
  setup
  printf '%s\n' 'sfm 1.3.0-rc.1 (abc123)' >"$DOCKER_STUB_DIR/wrong-version"
  run_script "$upgrade" --skip-backup 1.3.0
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "the server reports 'sfm 1.3.0-rc.1 (abc123)', not release 1.3.0" "message"
  assert_not_contains "$out" 'upgraded from' "success would be incorrect"
}

test_reports_a_failed_running_version_check() {
  setup
  touch "$DOCKER_STUB_DIR/up-version-fails"
  run_script "$upgrade" --skip-backup 1.3.0
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" 'could not verify the running version of release 1.3.0' "message"
}

test_accepts_generic_semver_for_a_custom_image() {
  setup
  local target=220.101.1000-beta.1
  echo 'SFM_IMAGE=registry.example.org/production/sfm-server' >>"$SFM_ENV_FILE"
  mv "$SFM_ROOT/docs/releases/1.3.0.md" "$SFM_ROOT/docs/releases/$target.md"
  run_script "$upgrade" --skip-backup "$target"
  assert_eq "$code" 0 "exit code"
  assert_eq "$(env_value SFM_VERSION)" "$target" "new version in .env"
  assert_eq "$(cat "$DOCKER_STUB_DIR/up-version")" "$target" "running version"
}

run_tests
