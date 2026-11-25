#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
# shellcheck source=infra/models/tests/helpers.sh
. "$(dirname "$0")/helpers.sh"

inventory="$KIT/scripts/inventory.sh"

# An ssh that accepts key access and runs the remote command on this machine, reading the
# script from stdin and parsing the joined arguments again exactly as the real one would. The
# "host" it answers for has no GPU.
ssh_that_works() {
  mkdir -p "$TMP/root/proc/net" "$TMP/root/etc" "$TMP/root/sys/class/drm"
  printf 'PRETTY_NAME="Debian GNU/Linux 13 (trixie)"\n' > "$TMP/root/etc/os-release"
  stub ssh '
while [ "$1" = "-o" ]; do shift 2; done
shift                       # the target
[ "$1" = true ] && exit 0   # the key-access check
SFM_PROBE_ROOT="$TMP/root" exec sh -c "$*"'
  stub docker 'exit 1'
}

test_inventory_stops_without_key_access() {
  stub ssh 'echo "tester@gpu.example: Permission denied (publickey,password)." >&2; exit 255'
  run bash "$inventory" tester@gpu.example
  assert_eq "$CODE" 4 "exit code"
  assert_eq "$OUT" "" "nothing may be reported for a host that was not reached"
  assert_contains "$ERR" "cannot open an SSH session to tester@gpu.example with a key"
  assert_contains "$ERR" "this kit never uses passwords"
  assert_contains "$ERR" "Ask the owner of the host to install your public key"
  assert_eq "$(calls ssh | wc -l | tr -d ' ')" 1 "only the access check may run"
  assert_contains "$(calls ssh)" "BatchMode=yes"
  assert_contains "$(calls ssh)" "PasswordAuthentication=no"
}

test_inventory_runs_the_probe_over_ssh() {
  ssh_that_works
  run bash "$inventory" --models-dir /data/models --ports "8000 8001" tester@gpu.example
  assert_eq "$CODE" 0 "exit code"
  assert_eq "$(printf '%s\n' "$OUT" | sed -n 1p)" "inventory.target=tester@gpu.example"
  case "$(printf '%s\n' "$OUT" | sed -n 2p)" in
    inventory.date=20[0-9][0-9]-[01][0-9]-[0-3][0-9]T[0-2][0-9]:[0-5][0-9]:[0-6][0-9]Z) ;;
    *) fail "second line is not a UTC timestamp: $(printf '%s\n' "$OUT" | sed -n 2p)" ;;
  esac
  assert_contains "$OUT" "host.os=Debian GNU/Linux 13 (trixie)"
  assert_contains "$OUT" "gpu.count=0"
  assert_contains "$OUT" "disk.models_dir=/data/models"
  assert_contains "$OUT" "port.8001=free"
  assert_not_contains "$OUT" "port.8002=" "only the requested ports are probed"
  assert_eq "$(calls ssh | wc -l | tr -d ' ')" 2 "one access check, one probe"
  local probe_call
  probe_call="$(calls ssh | sed -n 2p)"
  assert_contains "$probe_call" "BatchMode=yes"
  assert_contains "$probe_call" "$(printf 'tester@gpu.example\tsh\t-s\t--\t/data/models\t8000\t8001')"
}

test_inventory_rejects_unsafe_arguments() {
  ssh_that_works
  run bash "$inventory" --models-dir '/srv/models; reboot' tester@gpu.example
  assert_eq "$CODE" 2 "exit code for a path with shell characters"
  run bash "$inventory" --models-dir relative/dir tester@gpu.example
  assert_eq "$CODE" 2 "exit code for a relative path"
  run bash "$inventory" --ports '8000;id' tester@gpu.example
  assert_eq "$CODE" 2 "exit code for ports with shell characters"
  run bash "$inventory"
  assert_eq "$CODE" 2 "exit code without a target"
  assert_contains "$ERR" "usage: inventory.sh"
  assert_eq "$(calls ssh)" "" "no SSH call for invalid arguments"
}

# The same advice for every failure hid the cause: what ssh said comes first (minor 8).
test_inventory_shows_what_ssh_said() {
  stub ssh 'echo "ssh: Could not resolve hostname gpu.example: Name or service not known" >&2; exit 255'
  run bash "$inventory" tester@gpu.example
  assert_eq "$CODE" 4 "exit code"
  assert_contains "$ERR" "sfm: ssh said: ssh: Could not resolve hostname gpu.example: Name or service not known"
}

run_tests "$@"
