#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Shared helpers for the kit's tests. Source it from a *.test.sh file; do not run it.
# Tests never reach a host, a GPU or the network: docker, ssh and curl are stubs.
# shellcheck disable=SC2034 # KIT, OUT, ERR and CODE are read by the test files
set -euo pipefail

KIT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
TMP="$(mktemp -d)"
trap 'rm -rf "$TMP"' EXIT
STUB_BIN="$TMP/bin"
STUB_LOG="$TMP/calls.log"
mkdir -p "$STUB_BIN"
: > "$STUB_LOG"
export STUB_LOG TMP
PATH="$STUB_BIN:$PATH"

FAILED=0
CURRENT=""
OUT="" ERR="" CODE=0

# stub NAME [BODY]: puts an executable NAME first on PATH. Each call appends one line to
# $STUB_LOG (NAME, then every argument, tab-separated) and then runs BODY (bash; default exit 0).
stub() {
  local name="$1" body="${2:-exit 0}"
  {
    printf '#!/usr/bin/env bash\n'
    printf '{ printf "%%s" "%s"; for a in "$@"; do printf "\\t%%s" "$a"; done; printf "\\n"; } >> "$STUB_LOG"\n' "$name"
    printf '%s\n' "$body"
  } > "$STUB_BIN/$name"
  chmod +x "$STUB_BIN/$name"
}

# calls NAME: the logged calls of one stub, one per line (empty when it was never called).
calls() { grep "^$1	" "$STUB_LOG" || true; }
reset_calls() { : > "$STUB_LOG"; }

# run CMD...: runs CMD, leaving stdout in OUT, stderr in ERR and the exit code in CODE.
run() {
  set +e
  OUT="$("$@" 2>"$TMP/stderr")"
  CODE=$?
  set -e
  ERR="$(cat "$TMP/stderr")"
}

fail() { echo "  FAIL [$CURRENT]: $1" >&2; FAILED=1; }
assert_eq() { [ "$1" = "$2" ] || fail "${3:-values differ}: got '$1', want '$2'"; }
assert_contains() { case "$1" in *"$2"*) ;; *) fail "${3:-text is missing}: '$2' not in: $1" ;; esac; }
assert_not_contains() { case "$1" in *"$2"*) fail "${3:-text must not appear}: '$2' in: $1" ;; *) ;; esac; }
# assert_every_line TEXT NEEDLE: every non-empty line of TEXT contains NEEDLE. Loops that assert
# must not read from a pipe: the pipe runs them in a subshell, where fail is lost.
assert_every_line() {
  local line
  while IFS= read -r line; do
    [ -z "$line" ] || assert_contains "$line" "$2"
  done <<EOF
$1
EOF
}

# t NAME: starts a test case with no stubs, no calls and nothing else left in $TMP.
# run_tests "$@": runs the named test functions, or every function called test_*, and prints
# PASS or exits 1.
t() {
  CURRENT="$1"
  rm -f "$STUB_BIN"/*
  find "$TMP" -mindepth 1 -maxdepth 1 ! -name bin -exec rm -rf {} +
  : >"$STUB_LOG"
}
run_tests() {
  local fn list
  if [ "$#" -gt 0 ]; then list="$*"; else list="$(declare -F | awk '$3 ~ /^test_/ {print $3}')"; fi
  for fn in $list; do
    t "$fn"
    "$fn"
  done
  if [ "$FAILED" -eq 0 ]; then echo "PASS"; else echo "FAILED" >&2; exit 1; fi
}

# sha256: the SHA-256 of stdin, as lowercase hex.
sha256() {
  if command -v sha256sum >/dev/null 2>&1; then sha256sum | cut -c1-64; else shasum -a 256 | cut -c1-64; fi
}

# fake_host: an empty Linux root for host-probe.sh at $TMP/root (no GPU, nothing listening) and an
# ssh stub that accepts key access and runs the remote command on this machine, as the real host
# would: like OpenSSH, it joins the arguments into one string that a shell parses again, so a
# quoting mistake in the kit shows here too. Docker's own ssh call ("docker system dial-stdio")
# succeeds and does nothing.
fake_host() {
  mkdir -p "$TMP/root/proc/net" "$TMP/root/etc" "$TMP/root/sys/class/drm" "$TMP/root/dev/dri"
  printf 'PRETTY_NAME="Ubuntu 24.04.3 LTS"\n' >"$TMP/root/etc/os-release"
  printf '  sl  local_address rem_address   st\n' >"$TMP/root/proc/net/tcp"
  : >"$TMP/root/proc/net/tcp6"
  stub ssh '
while [ "$#" -gt 0 ]; do
  case "$1" in
    -o | -l | -p) shift 2 ;;
    --) shift; break ;;
    -*) shift ;;
    *) break ;;
  esac
done
shift
case "$*" in true | "docker system dial-stdio") exit 0 ;; esac
SFM_PROBE_ROOT="$TMP/root" exec sh -c "$*"'
}

# listen PORT: the fake host gets a TCP listener on PORT.
listen() {
  printf '   0: 00000000:%04X 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1 1\n' "$1" >>"$TMP/root/proc/net/tcp"
}

# docker_stub: records DOCKER_HOST of every call in $TMP/docker_host.log and, for `docker compose` on
# this machine (not on the fake host), the names of the SFM_* variables in its environment in
# $TMP/docker_env.log, answers `docker ps` with $TMP/docker_ps,
# `docker compose ... ps` with $TMP/compose_ps and Docker's root directory with
# $TMP/root/var/lib/docker. With an ssh:// DOCKER_HOST it first calls ssh the way Docker 29.5.2 does:
#   ssh -l USER -o ConnectTimeout=30 -T -- HOST docker system dial-stdio
docker_stub() {
  stub docker '
printf "%s\n" "${DOCKER_HOST:-}" >>"$TMP/docker_host.log"
[ "$1" != compose ] || [ -n "${SFM_PROBE_ROOT:-}" ] || printf "%s\n" "$(env | sed -n "s/^\(SFM_[A-Za-z0-9_]*\)=.*/\1/p" | tr "\n" " ")" >>"$TMP/docker_env.log"
case "$1" in
  version) echo 29.0.0 ;;
  info) case "$*" in *DockerRootDir*) echo "$TMP/root/var/lib/docker" ;; esac ;;
  ps) cat "$TMP/docker_ps" 2>/dev/null || true ;;
  compose)
    if [ -n "${DOCKER_HOST:-}" ]; then
      h="${DOCKER_HOST#ssh://}"
      ssh -l "${h%%@*}" -o ConnectTimeout=30 -T -- "${h#*@}" docker system dial-stdio || exit 1
    fi
    case " $* " in *" ps "*) cat "$TMP/compose_ps" 2>/dev/null || true ;; esac
    ;;
esac'
}

# hf_stub REPO COMMIT: a curl that serves a public Hugging Face repository from $TMP/hf/files.
# The revision API answers COMMIT; the tree API lists the files with an object id ("oid", here the
# first 40 hex digits of the SHA-256) and, for *.gguf and *.safetensors, their SHA-256 like LFS
# files, or prints $TMP/hf/tree.json when the test wrote one, and writes $TMP/hf/headers (if any)
# to the -D file; resolve URLs copy the file to the -o target, appending to it when called with
# -C -, and answer 404 for a file that is not there. -w prints the HTTP status.
hf_stub() {
  mkdir -p "$TMP/hf/files"
  printf '%s\n' "$1" >"$TMP/hf/repo"
  printf '%s\n' "$2" >"$TMP/hf/commit"
  stub curl '
repo="$(cat "$TMP/hf/repo")" commit="$(cat "$TMP/hf/commit")" files="$TMP/hf/files"
out="" resume="" url="" fmt="" headers=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift 2 ;;
    -C) resume="$2"; shift 2 ;;
    -w) fmt="$2"; shift 2 ;;
    -D) headers="$2"; shift 2 ;;
    --proto | --proto-redir | --max-time | --retry | --retry-delay | -K | -H) shift 2 ;;
    -*) shift ;;
    *) url="$1"; shift ;;
  esac
done
digest() { if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | cut -c1-64; else shasum -a 256 "$1" | cut -c1-64; fi; }
status() { [ -z "$fmt" ] || printf "%s" "${fmt//%\{http_code\}/$1}"; }
case "$url" in
  "https://huggingface.co/api/models/$repo/revision/"*) printf "{\"sha\":\"%s\"}\n" "$commit" ;;
  "https://huggingface.co/api/models/$repo/tree/$commit?recursive=true")
    if [ -n "$headers" ]; then cat "$TMP/hf/headers" >"$headers" 2>/dev/null || : >"$headers"; fi
    if [ -f "$TMP/hf/tree.json" ]; then cat "$TMP/hf/tree.json"; exit 0; fi
    cd "$files" && find . -type f | sed "s|^\./||" | sort | while IFS= read -r p; do
      n="$(wc -c <"$p" | tr -d " ")" d="$(digest "$p")"
      case "$p" in
        *.gguf | *.safetensors) printf "{\"type\":\"file\",\"oid\":\"%s\",\"size\":%s,\"path\":\"%s\",\"lfs\":{\"oid\":\"%s\"}}\n" "${d:0:40}" "$n" "$p" "$d" ;;
        *) printf "{\"type\":\"file\",\"oid\":\"%s\",\"size\":%s,\"path\":\"%s\"}\n" "${d:0:40}" "$n" "$p" ;;
      esac
    done | jq -s . ;;
  "https://huggingface.co/$repo/resolve/$commit/"*)
    p="${url#"https://huggingface.co/$repo/resolve/$commit/"}"
    [ -f "$files/$p" ] || { status 404; exit 22; }
    if [ "$resume" = "-" ] && [ -f "$out" ]; then
      tail -c +"$(($(wc -c <"$out") + 1))" "$files/$p" >>"$out"
    else
      cat "$files/$p" >"$out"
    fi
    status 200 ;;
  *) exit 22 ;;
esac'
}

# disk_free KIB: a df that reports KIB kilobytes available on every filesystem.
disk_free() {
  stub df "printf 'Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/sda1 999999999 1 $1 1%% /\n'"
}
