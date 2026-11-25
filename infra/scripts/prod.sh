#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Usage: prod.sh check | up [ARGS...] | pull [ARGS...] | COMMAND [ARGS...]
# Run Compose commands against the SFM production project.
set -euo pipefail

# shellcheck source=lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

check_environment() {
  local permissions version
  permissions="$(stat -c '%a' "$SFM_ENV_FILE" 2>/dev/null || stat -f '%Lp' "$SFM_ENV_FILE")"
  if (( (8#$permissions & 004) != 0 )); then
    log "WARNING: $SFM_ENV_FILE can be read by every user of this host." \
      "Fix: chmod 600 $SFM_ENV_FILE"
  elif (( (8#$permissions & 040) != 0 )); then
    log "WARNING: $SFM_ENV_FILE can be read by its group. Fix: chmod 600 $SFM_ENV_FILE"
  fi
  version=${SFM_VERSION-$(env_value SFM_VERSION)}
  if [ -z "$version" ]; then
    # Compose requires an image tag even for a preflight-only run. Give it a renderable tag and
    # pass the real empty value to the check so it can report all the missing settings together.
    SFM_VERSION=0.0.0 dc run --rm --no-deps -T -e SFM_VERSION= preflight
  else
    dc run --rm --no-deps -T preflight
  fi
}

active_mode() {
  local services=$1 mode
  for mode in http tls-provided tls-auto; do
    if grep -qxF "proxy-$mode" <<<"$services"; then
      printf '%s\n' "$mode"
      return
    fi
  done
}

remove_inactive_services() {
  local services=$1 service id ids
  for service in proxy-http proxy-tls-provided proxy-tls-auto qdrant; do
    if grep -qxF "$service" <<<"$services"; then
      continue
    fi
    ids="$(docker ps -aq --filter "label=com.docker.compose.project=$SFM_PROJECT" \
      --filter "label=com.docker.compose.service=$service")"
    [ -n "$ids" ] || continue
    log "removing $service: its profile is not in COMPOSE_PROFILES any more"
    while IFS= read -r id; do
      [ -n "$id" ] || continue
      docker rm -f "$id" >/dev/null
    done <<<"$ids"
  done
}

warn_about_setup() {
  local response
  if response="$(dc exec -T "proxy-$1" wget -q -O - http://server:8080/v1/setup 2>/dev/null)" &&
      grep -Eq '"needed"[[:space:]]*:[[:space:]]*true' <<<"$response"; then
    log "WARNING: this server has no administrator yet," \
      "and whoever reaches it first can become one."
    log "Create it now: docs/hosting/install.md#create-the-first-administrator"
  fi
}

if [ "$#" -eq 0 ] || { [ "$1" = check ] && [ "$#" -ne 1 ]; }; then
  sed -n 's/^# \(Usage:.*\)/\1/p' "${BASH_SOURCE[0]}" >&2
  exit 2
fi
require_env_file
case "$1" in
  check) check_environment ;;
  up)
    shift
    check_environment
    services="$(dc config --services)" ||
      die "could not load the Compose configuration. Fix: check the Compose diagnostic above"
    active="$(active_mode "$services")"
    if [ -z "$active" ]; then
      die "could not determine the active proxy. Fix: set one network mode in COMPOSE_PROFILES"
    fi
    remove_inactive_services "$services"
    dc up -d --wait "$@"
    warn_about_setup "$active"
    ;;
  pull)
    shift
    check_environment
    dc pull "$@"
    ;;
  *) dc "$@" ;;
esac
