#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Helpers for the script tests. Source it from a *.test.sh file, define test_* functions,
# then call run_tests. Works with bash 3.2 (macOS) and newer.
# shellcheck disable=SC2034  # the variables are for the test files that source this one

tests_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
scripts_dir="$(cd "$tests_dir/.." && pwd)"
repo_root="$(cd "$scripts_dir/../.." && pwd)"

sandbox="$(mktemp -d)"
trap 'rm -rf "${sandbox:?}"' EXIT

fail() {
  echo "FAIL: $*" >&2
  exit 1
}

assert_eq() { # got want what
  [ "$1" = "$2" ] || fail "$3: got '$1', want '$2'"
}

assert_contains() { # haystack needle what
  case "$1" in
    *"$2"*) ;;
    *) fail "$3: '$2' not found in: $1" ;;
  esac
}

assert_not_contains() { # haystack needle what
  case "$1" in
    *"$2"*) fail "$3: '$2' must not appear in: $1" ;;
  esac
}

# run_script SCRIPT ARGS... runs a script with bash and sets $out (stdout and stderr) and $code.
run_script() {
  set +e
  out="$(bash "$@" 2>&1)"
  code=$?
  set -e
}

# use_docker_stub puts the fake docker first on PATH. Every call is appended, one line per call,
# to $DOCKER_STUB_DIR/calls.log; $DOCKER_STUB_DIR/rules.sh (bash, optional) decides output and
# exit status from "$args", the arguments joined by spaces.
use_docker_stub() {
  DOCKER_STUB_DIR="$sandbox/docker-stub"
  rm -rf "${DOCKER_STUB_DIR:?}"
  mkdir -p "$DOCKER_STUB_DIR"
  : >"$DOCKER_STUB_DIR/calls.log"
  export DOCKER_STUB_DIR
  case ":$PATH:" in
    *":$tests_dir/stubs:"*) ;;
    *) PATH="$tests_dir/stubs:$PATH" && export PATH ;;
  esac
}

# docker_rules writes the rules file of the fake docker from standard input.
docker_rules() { cat >"$DOCKER_STUB_DIR/rules.sh"; }

calls() { cat "$DOCKER_STUB_DIR/calls.log"; }

# call_line prints the 1-based line of the first recorded docker call containing $1, or nothing.
call_line() {
  DOCKER_STUB_NEEDLE="$1" awk 'index($0, ENVIRON["DOCKER_STUB_NEEDLE"]) { print NR; exit }' \
    "$DOCKER_STUB_DIR/calls.log"
}

assert_called() { # needle
  [ -n "$(call_line "$1")" ] || fail "docker was not called with: $1
calls were:
$(calls)"
}

assert_not_called() { # needle
  [ -z "$(call_line "$1")" ] || fail "docker must not be called with: $1
calls were:
$(calls)"
}

assert_order() { # first second
  local a b
  a="$(call_line "$1")"
  b="$(call_line "$2")"
  [ -n "$a" ] && [ -n "$b" ] && [ "$a" -lt "$b" ] || fail "expected '$1' before '$2'
calls were:
$(calls)"
}

# run_tests runs every test_* function of the calling file, in name order, each in a subshell
# with a fresh $sandbox/t directory, and prints PASS when all pass.
run_tests() {
  local t
  for t in $(declare -F | awk '{print $3}' | grep '^test_' | sort); do
    rm -rf "${sandbox:?}/t"
    mkdir -p "$sandbox/t"
    # Running the test outside a conditional keeps errexit active in the subshell.
    ("$t")
    echo "ok $t"
  done
  echo "PASS"
}
