#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Shared by the kit's scripts. Source it; it has no side effects.
# Exit codes used across the kit: 0 ok, 1 failed check or remote failure, 2 usage or
# configuration error, 3 port in use, 4 no SSH key access, 5 not enough disk space.

# Every ssh call of the kit uses these. BatchMode makes ssh fail instead of asking for a password.
# shellcheck disable=SC2034 # used by the scripts that source this file
SFM_SSH_OPTS=(-o BatchMode=yes -o PasswordAuthentication=no -o KbdInteractiveAuthentication=no -o ConnectTimeout=10)

die() {
  local code="$1"
  shift
  printf 'sfm: %s\n' "$*" >&2
  exit "$code"
}

need() {
  local p
  for p in "$@"; do
    command -v "$p" >/dev/null 2>&1 || die 2 "missing required program: $p"
  done
}

# env_get FILE KEY: the value of the last KEY=VALUE line, without surrounding quotes.
env_get() {
  sed -n "s/^[[:space:]]*$2=//p" "$1" | tail -n 1 | sed -e 's/^"\(.*\)"$/\1/' -e "s/^'\(.*\)'\$/\1/"
}

# ssh_check TARGET: exits 4 unless a key-only SSH session to TARGET works. What ssh said comes first:
# a missing key, a changed host key and a name that does not resolve need different fixes.
ssh_check() {
  local said
  if ! said="$(ssh "${SFM_SSH_OPTS[@]}" "$1" true 2>&1 >/dev/null)"; then
    printf 'sfm: cannot open an SSH session to %s with a key.\n' "$1" >&2
    [ -z "$said" ] || printf 'sfm: ssh said: %s\n' "$(printf '%s\n' "$said" | tail -n 1)" >&2
    printf 'sfm: this kit never uses passwords. Ask the owner of the host to install your public key\n' >&2
    printf 'sfm: and to confirm the host key is in your known_hosts, then run this again.\n' >&2
    exit 4
  fi
}

# runtime_variants RUNTIME: the variants (Compose profiles) that a runtime's recipes offer.
runtime_variants() {
  case "$1" in
    vllm) echo "nvidia amd intel" ;;
    llamacpp) echo "cuda rocm vulkan" ;;
    whisper) echo "cpu cuda vulkan" ;;
    *) return 1 ;;
  esac
}

# image_gib RUNTIME: the free space, in GiB, that Docker's directory needs before one of the runtime's
# images is pulled (the download and the unpacked layers, with room to spare). A host file can lower
# or raise it with SFM_DOCKER_MIN_FREE_GIB.
image_gib() {
  case "$1" in
    vllm) echo 40 ;;
    llamacpp) echo 15 ;;
    whisper) echo 5 ;;
    *) return 1 ;;
  esac
}

# default_port FUNCTION: the kit's standard port (contract §5).
default_port() {
  case "$1" in
    chat) echo 8000 ;;
    embed) echo 8001 ;;
    rerank) echo 8002 ;;
    asr) echo 8003 ;;
    *) return 1 ;;
  esac
}

# without_sfm_env [ENV_ARGS...] CMD...: runs `env ENV_ARGS CMD` with every exported SFM_* variable
# removed. Compose takes a variable of the environment before the one of --env-file, so an SFM_*
# left exported in the user's shell would win over the host file.
without_sfm_env() {
  local v drop=()
  for v in $(compgen -e); do
    case "$v" in SFM_*) drop+=(-u "$v") ;; esac
  done
  env ${drop[@]+"${drop[@]}"} "$@"
}

# remote_docker TARGET ARGS...: runs `docker ARGS` against TARGET's Docker over SSH and returns
# docker's exit code. Docker starts ssh by itself; a wrapper first on PATH adds SFM_SSH_OPTS to
# those calls too, so they can never fall back to a password prompt.
remote_docker() {
  local target="$1" real wrap rc=0
  shift
  real="$(command -v ssh)" || die 2 "missing required program: ssh"
  wrap="$(mktemp -d)"
  {
    printf '#!/bin/sh\nexec "%s"' "$real"
    printf ' %s' "${SFM_SSH_OPTS[@]}"
    printf ' "$@"\n'
  } >"$wrap/ssh"
  chmod +x "$wrap/ssh"
  without_sfm_env -u DOCKER_CONTEXT PATH="$wrap:$PATH" DOCKER_HOST="ssh://$target" docker "$@" || rc=$?
  rm -f "$wrap/ssh"
  rmdir "$wrap"
  return "$rc"
}
