#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Creates the development .env from the example, with a random database password and a random
# secret key. PostgreSQL keeps the password it was first started with, so an existing .env keeps
# its password. An existing .env without a usable secret key (one written before the key
# existed, or the example's placeholder) gets a random one: a new key only signs users out.
#
# Usage: dev-env.sh EXAMPLE TARGET
set -euo pipefail

example="$1"
target="$2"

new_key() { openssl rand -base64 32; }

if [ ! -f "$target" ]; then
  umask 077 # the file holds the database password and the secret key
  password="$(openssl rand -hex 16)"
  # Base64 never contains "|", the delimiter of the second expression.
  sed -e "s/^SFM_POSTGRES_PASSWORD=.*/SFM_POSTGRES_PASSWORD=$password/" \
    -e "s|^SFM_SECRET_KEY=.*|SFM_SECRET_KEY=$(new_key)|" "$example" >"$target"
  echo "created $target with a random database password and secret key"
  exit 0
fi

if ! grep -q '^SFM_SECRET_KEY=' "$target"; then
  printf 'SFM_SECRET_KEY=%s\n' "$(new_key)" >>"$target"
  echo "added a random SFM_SECRET_KEY to $target"
elif grep -Eq '^SFM_SECRET_KEY=(change-me)?$' "$target"; then
  updated="$(sed -E "s|^SFM_SECRET_KEY=(change-me)?$|SFM_SECRET_KEY=$(new_key)|" "$target")"
  printf '%s\n' "$updated" >"$target" # rewrites in place, so the file keeps its mode
  echo "replaced the placeholder SFM_SECRET_KEY in $target with a random one"
fi
