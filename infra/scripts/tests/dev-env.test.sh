#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail

script="$(cd "$(dirname "$0")/.." && pwd)/dev-env.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fail() { echo "FAIL: $1" >&2; exit 1; }

printf '# a comment\nSFM_POSTGRES_PASSWORD=change-me\nSFM_HTTP_PORT=8080\nSFM_SECRET_KEY=change-me\n' >"$tmp/example"

# key_ok FILE: the file has exactly one SFM_SECRET_KEY, and it is base64 of 32 bytes.
key_ok() {
  [ "$(grep -c '^SFM_SECRET_KEY=' "$1")" = 1 ] || return 1
  local key
  key="$(grep '^SFM_SECRET_KEY=' "$1" | cut -d= -f2-)"
  [ "$(printf '%s' "$key" | openssl base64 -d -A | wc -c)" -eq 32 ]
}

bash "$script" "$tmp/example" "$tmp/.env" >/dev/null || fail "first run failed"
[ -f "$tmp/.env" ] || fail ".env was not created"
password="$(grep '^SFM_POSTGRES_PASSWORD=' "$tmp/.env" | cut -d= -f2-)"
[ "$password" != "change-me" ] || fail "the example password was kept"
grep -Eq '^[A-Za-z0-9]{32}$' <<<"$password" || fail "the password is not 32 letters and digits: $password"
grep -qx 'SFM_HTTP_PORT=8080' "$tmp/.env" || fail "the other settings were not copied"
grep -qx '# a comment' "$tmp/.env" || fail "the comments were not copied"
key_ok "$tmp/.env" || fail "the secret key is not one line of base64 of 32 bytes"
[ -n "$(find "$tmp/.env" -perm 600)" ] || fail "the .env holds secrets and must be readable by its owner only"

before="$(cat "$tmp/.env")"
bash "$script" "$tmp/example" "$tmp/.env" >/dev/null || fail "second run failed"
[ "$(cat "$tmp/.env")" = "$before" ] || fail "an existing .env must be left as it is"

# An .env written before the secret key existed gets one, and nothing else changes.
printf 'SFM_POSTGRES_PASSWORD=kept\nSFM_HTTP_PORT=8081\n' >"$tmp/old.env"
bash "$script" "$tmp/example" "$tmp/old.env" >/dev/null || fail "run on an old .env failed"
key_ok "$tmp/old.env" || fail "an old .env did not get a secret key"
[ "$(grep -v '^SFM_SECRET_KEY=' "$tmp/old.env")" = "$(printf 'SFM_POSTGRES_PASSWORD=kept\nSFM_HTTP_PORT=8081')" ] ||
  fail "adding the key changed other settings"

# The placeholder copied from the example can never work: it is replaced in place.
printf 'SFM_POSTGRES_PASSWORD=kept\nSFM_SECRET_KEY=change-me\nSFM_HTTP_PORT=8081\n' >"$tmp/copied.env"
chmod 640 "$tmp/copied.env"
bash "$script" "$tmp/example" "$tmp/copied.env" >/dev/null || fail "run on a copied .env failed"
key_ok "$tmp/copied.env" || fail "the placeholder key was not replaced"
[ -n "$(find "$tmp/copied.env" -perm 640)" ] || fail "replacing the key changed the file mode"
[ "$(sed -n 3p "$tmp/copied.env")" = "SFM_HTTP_PORT=8081" ] || fail "replacing the key moved other lines"
echo "PASS"
