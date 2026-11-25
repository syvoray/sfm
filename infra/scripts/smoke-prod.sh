#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Smoke test of the production profile. Usage: smoke-prod.sh [--keep]
# The server image is built from this checkout; the stack runs in http mode on 127.0.0.1;
# files go in through the proxy; a backup is restored into a second, empty stack, and the same
# files come out of it. Last line on success: SMOKE-PROD PASS
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
scripts="$root/infra/scripts"
keep="${1:-}"
if [ "$#" -gt 1 ] || { [ "$#" -eq 1 ] && [ "$keep" != --keep ]; }; then
  printf 'Usage: smoke-prod.sh [--keep]\n' >&2
  exit 2
fi

umask 077
work="$(mktemp -d)"
run_id="$(printf '%s' "${work##*/}" | tr '[:upper:].' '[:lower:]-')"
template_project="sfm-smoke-template-$run_id"
source_project="sfm-smoke-prod-$run_id"
restore_project="sfm-smoke-restore-$run_id"
image=sfm-server-smoke
version=0.0.0-smoke
port=28080
api="http://127.0.0.1:$port"
key="$(head -c 32 /dev/urandom | base64)"
prod="$root/infra/compose/prod"
fixture="$work/infra/compose/prod"
export SFM_COMPOSE_FILE="$fixture/docker-compose.yml"
export SFM_ENV_FILE="$work/no-stack.env"
# shellcheck source=lib.sh
. "$scripts/lib.sh"

unset SFM_VERSION SFM_IMAGE SFM_POSTGRES_PASSWORD SFM_SECRET_KEY COMPOSE_PROFILES SFM_BIND_ADDR
unset SFM_HTTP_PORT SFM_METRICS_PORT SFM_WORKER_METRICS_PORT SFM_IMPORT_DIR SFM_EDGE_SUBNET
unset SFM_TLS_CERT_FILE SFM_TLS_KEY_FILE SFM_QDRANT_URL SFM_QDRANT_TLS
unset SFM_QDRANT_API_KEY SFM_QDRANT_PREFIX SFM_PROXY_TRUSTED_PROXIES
unset SFM_AI_BOOTSTRAP_FILE SFM_AI_EXTERNAL SFM_SEARCH_STRICT SFM_AUTO_MIGRATE SFM_MAX_UPLOAD_BYTES

# use_stack PROJECT selects the stack the scripts and dc talk to.
use_stack() { export SFM_PROJECT="$1" SFM_ENV_FILE="$work/$1.env"; }

# write_env writes the environment of the current stack: http + bundled Qdrant on 127.0.0.1.
write_env() {
  cat >"$SFM_ENV_FILE" <<EOF
SFM_VERSION=$version
SFM_IMAGE=$image
SFM_POSTGRES_PASSWORD=$(head -c 24 /dev/urandom | base64 | tr '+/' '-_')
SFM_SECRET_KEY=$key
COMPOSE_PROFILES=http,qdrant
SFM_BIND_ADDR=127.0.0.1
SFM_HTTP_PORT=$port
SFM_METRICS_PORT=29090
SFM_WORKER_METRICS_PORT=29091
SFM_IMPORT_DIR=$work/import
SFM_MEM_QDRANT=1g
SFM_MEM_TIKA=1g
SFM_QDRANT_PREFIX=sfm
SFM_AI_EXTERNAL=deny
SFM_SEARCH_STRICT=false
EOF
  chmod 600 "$SFM_ENV_FILE"
  mkdir -p "$work/import"
}

finish() {
  local result=$? project cleanup_failed=0
  if [ "$keep" = --keep ]; then
    printf 'Smoke environment files and backups: %s\n' "$work" >&2
    return "$result"
  fi
  for project in "$source_project" "$restore_project"; do
    use_stack "$project"
    [ -f "$SFM_ENV_FILE" ] || continue
    dc down -v --remove-orphans >"$work/cleanup.log" 2>&1 || {
      printf 'SMOKE-PROD FAIL: cleanup of %s using %s\n' "$project" "$SFM_ENV_FILE" >&2
      cat "$work/cleanup.log" >&2
      cleanup_failed=1
    }
  done
  [ "$cleanup_failed" -eq 0 ] || return 1
  rm -rf "${work:?}"
  return "$result"
}
trap finish EXIT
fail() {
  echo "SMOKE-PROD FAIL: $1" >&2
  if [ -f "$SFM_ENV_FILE" ] && semver_valid "$(env_value SFM_VERSION)"; then
    dc logs --tail 40 server proxy-http >&2 || true
  fi
  exit 1
}
request() { curl --noproxy '*' --max-time 30 "$@"; }
status() { request -s -o /dev/null -w '%{http_code}' "$1" || true; }
wait_status() { # url wanted seconds
  for _ in $(seq "$3"); do [ "$(status "$1")" = "$2" ] && return 0; sleep 1; done
  return 1
}
sha() { sha256_file /dev/stdin; }

# API request shapes come from api/openapi.yaml (createFirstAdmin, login, createUpload).
auth_body='"email":"smoke@example.org","password":"smoke-password-1"'
auth_body+=',"device_name":"smoke","platform":"cli"'
api_setup() {
  request -fsS -X POST "$api/v1/setup" -H 'Content-Type: application/json' \
    -d "{\"name\":\"Smoke\",$auth_body}" | jq -er '.access_token | select(length > 0)'
}
api_login() {
  request -fsS -X POST "$api/v1/auth/login" -H 'Content-Type: application/json' -d "{$auth_body}" |
    jq -er '.access_token | select(length > 0)'
}
header_of() {
  tr -d '\r' | awk -v name="$1" 'tolower($1) == tolower(name) ":" { print $2 }'
}
tus_upload() { # TOKEN FILE: uploads FILE to the personal space root, prints the new file id
  local size meta loc
  size="$(file_bytes "$2")"
  meta="name $(printf '%s' "${2##*/}" | base64)"
  loc="$(request -fsS -D - -o /dev/null -X POST "$api/v1/uploads" -H "Authorization: Bearer $1" \
    -H 'Tus-Resumable: 1.0.0' -H "Upload-Length: $size" -H "Upload-Metadata: $meta" |
    header_of Location)" || return
  case "$loc" in
    /v1/uploads/*) ;;
    *) return 1 ;;
  esac
  request -fsS -D - -o /dev/null -X PATCH "$api$loc" \
    -H 'Tus-Resumable: 1.0.0' -H 'Upload-Offset: 0' \
    -H 'Content-Type: application/offset+octet-stream' --data-binary "@$2" | header_of Sfm-File-Id
}
content_sha() { request -fsS "$api/v1/files/$2/content" -H "Authorization: Bearer $1" | sha; }

# The production config directory may contain provider credentials or a live bootstrap file.
mkdir -p "$fixture/config" "$work/infra/scripts"
cp "$prod/docker-compose.yml" "$fixture/"
cp -R "$prod/caddy" "$fixture/"
cp "$scripts/lib.sh" "$scripts/prod-check.sh" "$work/infra/scripts/"

echo "P1. prod-check refuses the template as it is"
use_stack "$template_project"
cp "$prod/.env.example" "$SFM_ENV_FILE"
if out="$(bash "$scripts/prod.sh" check 2>&1)"; then fail "the template must be refused"; fi
for variable in SFM_VERSION SFM_SECRET_KEY SFM_POSTGRES_PASSWORD; do
  grep -q "ERROR $variable: is empty" <<<"$out" || fail "missing $variable was not reported"
done
[ -z "$(docker ps -aq --filter "label=com.docker.compose.project=$template_project")" ] ||
  fail "preflight left containers behind"

echo "P2. the production stack starts in http mode and becomes healthy"
docker build -q -t "$image:$version" --build-arg VERSION="$version" \
  --build-arg COMMIT=smoke "$root/server" >/dev/null ||
  fail "image build"
use_stack "$source_project"
write_env
bash "$scripts/prod.sh" up >/dev/null || fail "prod.sh up"
[ "$(request -fsS "$api/healthz")" = '{"status":"ok"}' ] || fail "/healthz through the proxy"
[ "$(request -fsS "$api/v1/server-info" | jq -er .version)" = "$version" ] || fail "version"

echo "P3. only the proxy and the loopback metrics are published"
for s in postgres qdrant tika; do
  ports="$(docker port "$(dc ps -q "$s")")" || fail "inspect published ports of $s"
  [ -z "$ports" ] || fail "$s publishes a port"
done
metrics="$(request -fsS http://127.0.0.1:29090/metrics)" || fail "server metrics request"
grep -q '^sfm_build_info' <<<"$metrics" || fail "server metrics on 127.0.0.1:29090"
[ "$(request -fsS http://127.0.0.1:29091/healthz)" = '{"status":"ok"}' ] ||
  fail "worker /healthz on 127.0.0.1:29091"
[ "$(status "$api/metrics")" = 404 ] || fail "/metrics must not be reachable through the proxy"

echo "P4. the proxy hides its identity and adds security headers"
headers="$(request -fsS -D - -o /dev/null "$api/healthz" | tr -d '\r')"
grep -qix 'x-content-type-options: nosniff' <<<"$headers" || fail "X-Content-Type-Options"
grep -qix 'referrer-policy: no-referrer' <<<"$headers" || fail "Referrer-Policy"
if grep -qiE '^(server|via):' <<<"$headers"; then fail "Server or Via header leaks: $headers"; fi

echo "P5. first administrator and two uploads through the proxy"
printf 'smoke-alpha: the lease is adjusted every year.\n' >"$work/smoke-alpha.txt"
head -c 3145728 /dev/urandom >"$work/smoke-beta.bin"
token="$(api_setup)" && [ -n "$token" ] || fail "first administrator"
id_a="$(tus_upload "$token" "$work/smoke-alpha.txt")" && [ -n "$id_a" ] ||
  fail "upload of the text file"
id_b="$(tus_upload "$token" "$work/smoke-beta.bin")" && [ -n "$id_b" ] ||
  fail "upload of the binary file"
sum_a="$(sha <"$work/smoke-alpha.txt")"
sum_b="$(sha <"$work/smoke-beta.bin")"
[ "$(content_sha "$token" "$id_a")" = "$sum_a" ] || fail "download of the text file"
[ "$(content_sha "$token" "$id_b")" = "$sum_b" ] || fail "download of the binary file"

echo "P6. backup.sh writes a complete backup and the stack serves again"
backup_dir="$(bash "$scripts/backup.sh" --dest "$work/backups" --keep 2 | tail -n 1)" ||
  fail "backup.sh"
for f in db.dump data.tar manifest SHA256SUMS; do
  [ -s "$backup_dir/$f" ] || fail "backup lacks $f"
done
wait_status "$api/readyz" 200 60 || fail "the server did not come back after the backup"
[ "$(content_sha "$token" "$id_b")" = "$sum_b" ] || fail "download after the backup"

echo "P7. restore.sh brings the backup into a new, empty stack"
dc down >/dev/null
use_stack "$restore_project"
write_env
bash "$scripts/restore.sh" "$backup_dir" >/dev/null || fail "restore.sh"

echo "P8. the restored stack serves the same files to the same user"
token="$(api_login)" && [ -n "$token" ] || fail "login on the restored stack"
[ "$(content_sha "$token" "$id_a")" = "$sum_a" ] || fail "restored text file differs"
[ "$(content_sha "$token" "$id_b")" = "$sum_b" ] || fail "restored binary file differs"

echo "P9. the rebuilt index finds a restored file by name"
found=0
for _ in $(seq 120); do
  if request -fsS -X POST "$api/v1/search" -H "Authorization: Bearer $token" \
    -H 'Content-Type: application/json' -d '{"query":"smoke-alpha"}' |
    jq -e --arg id "$id_a" 'any(.hits[]?; .file.id == $id)' >/dev/null; then
    found=1
    break
  fi
  sleep 1
done
[ "$found" = 1 ] || fail "search did not find the restored file within 120 s"

trap - EXIT
finish
echo "SMOKE-PROD PASS"
