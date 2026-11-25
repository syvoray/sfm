#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Validate the production environment passed to the Compose preflight service.
# Run with --key-check to print the fingerprint stored with backups.
# Neither mode prints secret values.
set -euo pipefail

export LC_ALL=C

key=${SFM_SECRET_KEY:-}
if [ "$#" -ne 0 ]; then
  if [ "$#" -ne 1 ] || [ "$1" != --key-check ]; then
    printf 'Usage: prod-check.sh [--key-check]\n' >&2
    exit 2
  fi
  [ -n "$key" ] || exit 1
  if command -v sha256sum >/dev/null; then
    hash="$(printf 'sfm-key-check:%s' "$key" | sha256sum)"
  else
    hash="$(printf 'sfm-key-check:%s' "$key" | shasum -a 256)"
  fi
  printf '%s\n' "${hash:0:16}"
  exit 0
fi

# shellcheck source=lib.sh
. "$(dirname "${BASH_SOURCE[0]}")/lib.sh"

errors=0
problem() {
  errors=$((errors + 1))
  printf 'ERROR %s: %s. Fix: %s\n' "$1" "$2" "$3"
}

warning() {
  printf 'WARN  %s: %s. Fix: %s\n' "$1" "$2" "$3"
}

lowercase() { tr '[:upper:]' '[:lower:]' <<<"$1"; }

matches() {
  case "$1" in
    *$'\n'*) return 1 ;;
  esac
  grep -Eq "$2" <<<"$1"
}

is_placeholder() {
  case "$(lowercase "$1")" in
    change-me|changeme|change_me|password|postgres|sfm|secret|example|admin) return 0 ;;
    *) return 1 ;;
  esac
}

check_credentials() {
  local version=${SFM_VERSION:-} password=${SFM_POSTGRES_PASSWORD:-} decoded
  local password_command="head -c 24 /dev/urandom | base64 | tr '+/' '-_' | tr -d '='"
  local password_fix="generate one with: $password_command"
  local key_fix="generate one with: head -c 32 /dev/urandom | base64"

  if [ -z "$version" ]; then
    problem SFM_VERSION "is empty" "set it to the release you install, for example 1.0.0"
  elif [ "$(lowercase "$version")" = latest ]; then
    problem SFM_VERSION "is 'latest', which makes upgrades and rollbacks unpredictable" \
      "set it to a release such as 1.0.0"
  elif ! semver_valid "$version"; then
    problem SFM_VERSION "is not a release number" \
      "use the number of a release without the leading v, for example 1.0.0"
  fi

  if [ -z "$password" ]; then
    problem SFM_POSTGRES_PASSWORD "is empty" "$password_fix"
  elif is_placeholder "$password"; then
    problem SFM_POSTGRES_PASSWORD "is a placeholder or a well-known default" "$password_fix"
  elif ! matches "$password" '^[A-Za-z0-9_-]+$'; then
    problem SFM_POSTGRES_PASSWORD \
      "has characters other than letters, digits, - and _ (it goes into a URL)" "$password_fix"
  elif [ "${#password}" -lt 16 ]; then
    problem SFM_POSTGRES_PASSWORD "is shorter than 16 characters" "$password_fix"
  fi

  # Keep binary bytes out of the shell and never send a decoder error to the log.
  if [ -z "$key" ]; then
    problem SFM_SECRET_KEY "is empty" "$key_fix"
  elif is_placeholder "$key"; then
    problem SFM_SECRET_KEY "is a placeholder or a well-known default" "$key_fix"
  elif ! matches "$key" '^[A-Za-z0-9+/]{43}=$' ||
      ! decoded="$(printf '%s' "$key" | base64 -d 2>/dev/null | od -An -v -tx1)" ||
      [ "$(wc -w <<<"$decoded")" -ne 32 ]; then
    problem SFM_SECRET_KEY "is not 32 bytes encoded in base64" "$key_fix"
  elif [ "$(tr -s '[:space:]' '\n' <<<"$decoded" | sort -u | grep -c .)" -lt 8 ]; then
    problem SFM_SECRET_KEY "is not random (it repeats the same few bytes)" "$key_fix"
  fi
}

check_tls_auto() {
  local domain=${SFM_DOMAIN:-} email=${SFM_ACME_EMAIL:-}
  local dns_pattern='^([A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?\.)+[A-Za-z]{2,}$'
  local nonpublic_suffix='\.(localhost|local|internal|lan|test|example|invalid|home\.arpa)$'
  if [ -z "$domain" ]; then
    problem SFM_DOMAIN "is empty" \
      "set it to the public DNS name of this server, e.g. files.example.com"
  elif ! matches "$domain" "$dns_pattern" ||
      matches "$(lowercase "$domain")" "$nonpublic_suffix"; then
    problem SFM_DOMAIN \
      "is not a public DNS name, so no certificate authority will issue a certificate for it" \
      "use a public name, or switch to tls-provided or http"
  fi
  if ! matches "$email" '^[^@[:space:]]+@[^@[:space:]]+\.[^@[:space:]]+$'; then
    problem SFM_ACME_EMAIL "is not an e-mail address" \
      "set it to an address you read; the certificate authority uses it for account notices"
  elif matches "$(lowercase "$email")" '@example\.(com|org|net)$'; then
    problem SFM_ACME_EMAIL "uses an example domain, which certificate authorities reject" \
      "set it to a real address"
  fi
  if [ "${SFM_HTTP_PORT:-80}" != 80 ] && [ "${SFM_HTTPS_PORT:-443}" != 443 ]; then
    local requirement="the certificate authority connects to one of them"
    warning SFM_HTTPS_PORT "neither port 80 nor 443 is published, and $requirement" \
      "publish 80 or 443, or forward them from your router to these ports"
  fi
}

certificate_covers() {
  local cert=$1 address=$2 option=-checkhost help result
  case "$address" in
    \[*\]) address="${address:1:${#address}-2}" ;;
  esac
  if [ "$address" != "${address#*:}" ] || matches "$address" '^[0-9]+(\.[0-9]+){3}$'; then
    option=-checkip
  fi
  # Some openssl-compatible CLIs lack these checks. The preflight image provides both.
  help="$(openssl x509 -help 2>&1)" || true
  case "$help" in
    *"$option"*) ;;
    *) return 0 ;;
  esac
  # OpenSSL 3.0 reports a mismatch in its output but still exits successfully.
  result="$(LC_ALL=C openssl x509 -in "$cert" -noout "$option" "$address" 2>/dev/null)" || return 1
  case "$result" in
    *' does match certificate') return 0 ;;
    *) return 1 ;;
  esac
}

check_tls_provided() {
  local cert=${SFM_CHECK_CERT_FILE:-/certs/cert.pem}
  local private_key=${SFM_CHECK_KEY_FILE:-/certs/key.pem}
  local cert_public="" key_public domain=${SFM_DOMAIN:-}
  local cert_fix="point it at the certificate chain file (PEM) on this host, as an absolute path"
  local key_fix="point it at the private key file (PEM) on this host, as an absolute path"
  if [ -z "$domain" ]; then
    problem SFM_DOMAIN "is empty" "set it to the name clients use, which the certificate must cover"
  fi
  if [ ! -s "$cert" ] || ! grep -q -- '-----BEGIN CERTIFICATE-----' "$cert" 2>/dev/null; then
    problem SFM_TLS_CERT_FILE "is unset, empty or not a PEM certificate" "$cert_fix"
  elif command -v openssl >/dev/null; then
    if ! cert_public="$(openssl x509 -in "$cert" -pubkey -noout 2>/dev/null)"; then
      problem SFM_TLS_CERT_FILE "is unset, empty or not a PEM certificate" "$cert_fix"
    elif ! openssl x509 -in "$cert" -checkend 0 -noout >/dev/null 2>&1; then
      problem SFM_TLS_CERT_FILE "has expired" "renew the certificate, then start again"
    elif [ -n "$domain" ] && ! certificate_covers "$cert" "$domain"; then
      problem SFM_TLS_CERT_FILE "does not cover SFM_DOMAIN" \
        "use a certificate for the hostname or IP address that clients use"
    fi
  fi
  if [ ! -s "$private_key" ] || ! grep -q -- 'PRIVATE KEY-----' "$private_key" 2>/dev/null; then
    problem SFM_TLS_KEY_FILE "is unset, empty or not a PEM private key" "$key_fix"
  elif grep -q ENCRYPTED "$private_key"; then
    problem SFM_TLS_KEY_FILE "is protected by a passphrase, which the proxy cannot ask for" \
      "store the key without a passphrase, readable only by root"
  elif command -v openssl >/dev/null; then
    if ! key_public="$(openssl pkey -in "$private_key" -passin pass: -pubout 2>/dev/null)"; then
      problem SFM_TLS_KEY_FILE "is unset, empty or not a PEM private key" "$key_fix"
    elif [ -n "$cert_public" ] && [ "$cert_public" != "$key_public" ]; then
      problem SFM_TLS_KEY_FILE "does not belong to the certificate in SFM_TLS_CERT_FILE" \
        "use the key that was generated with this certificate"
    fi
  fi
}

check_qdrant() {
  local bundled=$1 url=${SFM_QDRANT_URL:-} port
  if [ "$bundled" = true ]; then
    if [ -n "$url" ]; then
      problem SFM_QDRANT_URL "is set while the bundled vector database is enabled" \
        "either remove qdrant from COMPOSE_PROFILES or leave SFM_QDRANT_URL empty"
    fi
  elif [ -z "$url" ]; then
    local endpoint="host:port of the gRPC endpoint of your own"
    problem SFM_QDRANT_URL "is empty and the bundled vector database is not enabled" \
      "add qdrant to COMPOSE_PROFILES, or set SFM_QDRANT_URL to $endpoint"
  else
    port=${url##*:}
    if ! matches "$url" '^([A-Za-z0-9.-]+|\[[0-9A-Fa-f:]+\]):[0-9]{1,5}$' ||
        [ "$port" -lt 1 ] || [ "$port" -gt 65535 ]; then
      problem SFM_QDRANT_URL "is not host:port" \
        "write it without a scheme, for example 10.0.0.5:6334"
    fi
    if [ -z "${SFM_QDRANT_API_KEY:-}" ]; then
      warning SFM_QDRANT_API_KEY \
        "is empty, so anyone who reaches your vector database can read the index" \
        "enable an API key there and set it here"
    fi
  fi
  if ! matches "${SFM_QDRANT_PREFIX:-sfm}" '^[a-z][a-z0-9_]{0,31}$'; then
    local allowed="only lowercase letters, digits and _ (32 at most)"
    problem SFM_QDRANT_PREFIX \
      "must start with a lowercase letter and contain $allowed" \
      "use a prefix such as sfm"
  fi
}

check_credentials

mode_count=0
mode=""
bundled=false
profiles_value=${COMPOSE_PROFILES:-}
case "$profiles_value" in
  *$'\n'*)
    problem COMPOSE_PROFILES "contains a line break" "set the profiles on one line"
    profiles_value=""
    ;;
esac
IFS=, read -r -a profiles <<<"$profiles_value"
# Bash 3.2 treats the expansion of an empty array as unset under nounset.
for profile in ${profiles[@]+"${profiles[@]}"}; do
  case "$profile" in
    http|tls-provided|tls-auto)
      mode_count=$((mode_count + 1))
      mode=$profile
      ;;
    qdrant) bundled=true ;;
    *) problem COMPOSE_PROFILES "has an unknown profile '$profile'" \
      "use http, tls-provided or tls-auto, plus qdrant for the bundled vector database" ;;
  esac
done
if [ "$mode_count" -ne 1 ]; then
  problem COMPOSE_PROFILES "must name exactly one network mode (found $mode_count)" \
    "set it to http, tls-provided or tls-auto, optionally followed by ,qdrant"
else
  case "$mode" in
    http) warning COMPOSE_PROFILES "network mode http sends everything unencrypted" \
      "use it only on a private network or a VPN; otherwise switch to tls-provided or tls-auto" ;;
    tls-auto) check_tls_auto ;;
    tls-provided) check_tls_provided ;;
  esac
fi

check_qdrant "$bundled"
if [ "$errors" -ne 0 ]; then
  printf 'prod-check: %s error(s). Nothing was started.\n' "$errors"
  exit 1
fi
printf 'prod-check: OK\n'
