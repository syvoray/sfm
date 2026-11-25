#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail
# shellcheck source=testlib.sh
. "$(dirname "$0")/testlib.sh"

prod="$scripts_dir/prod.sh"

setup_env() { # COMPOSE_PROFILES value
  export SFM_ENV_FILE="$sandbox/t/.env"
  printf '%s\n' "SFM_VERSION=1.2.0" "COMPOSE_PROFILES=$1" >"$SFM_ENV_FILE"
  chmod 600 "$SFM_ENV_FILE"
  use_docker_stub
  active_services proxy-http qdrant
  stub_compose </dev/null
}

active_services() {
  printf '%s\n' preflight postgres server worker tika "$@" >"$DOCKER_STUB_DIR/services"
}

stub_compose() {
  {
    cat <<'EOF'
case "$args" in
  *"config --services"*) cat "$DOCKER_STUB_DIR/services"; exit ;;
esac
EOF
    cat
  } | docker_rules
}

test_up_checks_first_then_waits_for_health() {
  setup_env http,qdrant
  run_script "$prod" up
  assert_eq "$code" 0 "exit code"
  assert_order "run --rm --no-deps -T preflight" "up -d --wait"
  assert_order "config --services" "up -d --wait"
  assert_called "--env-file $SFM_ENV_FILE up -d --wait"
  assert_not_called "label=com.docker.compose.service=qdrant"
}

test_up_stops_when_the_check_fails() {
  setup_env http,qdrant
  docker_rules <<'EOF'
case "$args" in
  *"run --rm --no-deps -T preflight"*)
    echo "ERROR SFM_SECRET_KEY: is empty. Fix: generate one"
    exit 1 ;;
esac
EOF
  run_script "$prod" up
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "ERROR SFM_SECRET_KEY: is empty" "check output shown"
  assert_not_called "up -d --wait"
}

test_empty_version_can_reach_preflight() {
  setup_env http,qdrant
  printf 'SFM_VERSION=\n' >>"$SFM_ENV_FILE"
  docker_rules <<'EOF'
case "$args" in
  *"run --rm --no-deps -T -e SFM_VERSION= preflight"*)
    [ "$SFM_VERSION" = 0.0.0 ] || exit 3
    echo "ERROR SFM_VERSION: is empty"
    exit 1
    ;;
  *) exit 4 ;;
esac
EOF
  run_script "$prod" check
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "ERROR SFM_VERSION: is empty" "preflight diagnostic"
}

test_up_removes_the_proxy_of_the_previous_mode() {
  setup_env tls-auto,qdrant
  active_services proxy-tls-auto qdrant
  stub_compose <<'EOF'
case "$args" in *"com.docker.compose.service=proxy-http"*) echo 1a2b3c ;; esac
EOF
  run_script "$prod" up
  assert_eq "$code" 0 "exit code"
  assert_contains "$out" "removing proxy-http: its profile is not in COMPOSE_PROFILES any more" \
    "message"
  assert_called "rm -f 1a2b3c"
  assert_order "rm -f 1a2b3c" "up -d --wait"
  assert_not_called "com.docker.compose.service=proxy-tls-auto"
}

test_shell_profiles_win_over_file_profiles() {
  setup_env http,qdrant
  export COMPOSE_PROFILES=tls-provided,qdrant
  active_services proxy-tls-provided qdrant
  run_script "$prod" up
  assert_eq "$code" 0 "exit code"
  assert_called "com.docker.compose.service=proxy-http"
  assert_not_called "com.docker.compose.service=proxy-tls-provided"
  assert_called "exec -T proxy-tls-provided"
}

test_up_uses_the_effective_compose_services_for_inline_comments() {
  setup_env 'qdrant,http # private local deployment'
  run_script "$prod" up
  assert_eq "$code" 0 "inline comment accepted"
  assert_order "config --services" "up -d --wait"
  assert_called "exec -T proxy-http"
}

test_up_removes_inactive_qdrant_without_removing_its_volume() {
  setup_env http
  export SFM_PROJECT=sfm-switch
  active_services proxy-http
  stub_compose <<'EOF'
case "$args" in *"label=com.docker.compose.service=qdrant"*) echo 4d5e6f ;; esac
EOF
  run_script "$prod" up
  assert_eq "$code" 0 "exit code"
  local list_cmd="ps -aq --filter label=com.docker.compose.project=sfm-switch"
  assert_called "$list_cmd --filter label=com.docker.compose.service=qdrant"
  assert_order "rm -f 4d5e6f" "up -d --wait"
  assert_not_called "volume rm"
}

test_up_does_not_remove_services_when_compose_config_fails() {
  setup_env http,qdrant
  rm "$DOCKER_STUB_DIR/services"
  run_script "$prod" up
  assert_eq "$code" 1 "invalid Compose model"
  assert_not_called "rm -f"
  assert_not_called "up -d --wait"
}

test_up_warns_while_there_is_no_administrator() {
  setup_env http,qdrant
  stub_compose <<'EOF'
case "$args" in
  *"exec -T proxy-http wget -q -O - http://server:8080/v1/setup"*) echo '{"needed":true}' ;;
esac
EOF
  run_script "$prod" up
  assert_eq "$code" 0 "exit code"
  assert_contains "$out" "this server has no administrator yet" "reminder"
  stub_compose <<'EOF'
case "$args" in *"/v1/setup"*) echo '{"needed":false}' ;; esac
EOF
  run_script "$prod" up
  assert_not_contains "$out" "no administrator" "no reminder once set up"
}

test_check_warns_about_a_world_readable_env_file() {
  setup_env http,qdrant
  chmod 644 "$SFM_ENV_FILE"
  run_script "$prod" check
  assert_contains "$out" "can be read by every user of this host. Fix: chmod 600" "warning"
}

test_other_commands_go_to_compose() {
  setup_env http,qdrant
  run_script "$prod" logs --tail 5 server
  assert_eq "$code" 0 "exit code"
  assert_called "--env-file $SFM_ENV_FILE logs --tail 5 server"
  assert_not_called "preflight"
}

test_missing_env_file_says_how_to_create_it() {
  export SFM_ENV_FILE="$sandbox/t/missing/.env"
  use_docker_stub
  run_script "$prod" up
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" "not found. Fix: cp $sandbox/t/missing/.env.example $SFM_ENV_FILE" "fix"
  run_script "$prod"
  assert_eq "$code" 2 "usage"
  assert_contains "$out" "Usage: prod.sh check | up" "usage text"
}

run_tests
