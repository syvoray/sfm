#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Records what a GPU host has, over a key-only SSH session: runs host-probe.sh there (it only
# reads) and prints its key=value lines after the target and the date.
# Usage: inventory.sh [--models-dir DIR] [--ports "P1 P2 ..."] SSH_TARGET
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
# shellcheck source=infra/models/scripts/lib.sh
. "$here/lib.sh"

usage='usage: inventory.sh [--models-dir DIR] [--ports "P1 P2 ..."] SSH_TARGET'
models_dir=/srv/sfm/models
ports="8000 8001 8002 8003"
target=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    --models-dir)
      [ "$#" -ge 2 ] || die 2 "$usage"
      models_dir="$2"
      shift 2
      ;;
    --ports)
      [ "$#" -ge 2 ] || die 2 "$usage"
      ports="$2"
      shift 2
      ;;
    -*) die 2 "$usage" ;;
    *)
      [ -z "$target" ] || die 2 "$usage"
      target="$1"
      shift
      ;;
  esac
done
[ -n "$target" ] || die 2 "$usage"

# Both values travel on the remote command line: only plain characters get there.
case "$models_dir" in
  /*) ;;
  *) die 2 "--models-dir must be an absolute path: $models_dir" ;;
esac
case "$models_dir" in
  *[!A-Za-z0-9_./-]*) die 2 "--models-dir may hold only letters, digits and _ . / -: $models_dir" ;;
esac
case "$ports" in
  *[!0-9\ ]*) die 2 "--ports must be port numbers separated by spaces: $ports" ;;
esac
[ -n "${ports// /}" ] || die 2 "--ports must name at least one port"

need ssh
ssh_check "$target"
printf 'inventory.target=%s\n' "$target"
printf 'inventory.date=%s\n' "$(date -u +%Y-%m-%dT%H:%M:%SZ)"
# shellcheck disable=SC2086 # the ports are split on purpose, one argument each
ssh "${SFM_SSH_OPTS[@]}" "$target" sh -s -- "$models_dir" $ports < "$here/host-probe.sh" ||
  die 1 "the probe did not finish on $target"
