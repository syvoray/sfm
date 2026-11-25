#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail
# shellcheck source=testlib.sh
. "$(dirname "$0")/testlib.sh"

check="$scripts_dir/prod-check.sh"
good_pw="Zq7-fK2_mX9pL4vT8sWb"
# Public test fixture: bytes 0 through 31, with a fixed fingerprint.
good_key=AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8=

# check_with VAR=value... runs the check with the variables of a valid "http + bundled qdrant"
# installation plus the given ones (later values win). Sets $out and $code.
check_with() {
  set +e
  out="$(env -i PATH="$PATH" SFM_POSTGRES_PASSWORD="$good_pw" SFM_SECRET_KEY="$good_key" \
    SFM_VERSION=1.0.0 COMPOSE_PROFILES=http,qdrant SFM_QDRANT_PREFIX=sfm "$@" bash "$check" 2>&1)"
  code=$?
  set -e
}

test_accepts_a_valid_http_installation() {
  check_with
  assert_eq "$code" 0 "exit code"
  assert_contains "$out" "prod-check: OK" "final line"
  assert_contains "$out" \
    "WARN  COMPOSE_PROFILES: network mode http sends everything unencrypted" \
    "http warning"
}

test_rejects_the_template_as_is() {
  local line
  local settings=()
  while IFS= read -r line; do
    case "$line" in
      SFM_VERSION=*|SFM_POSTGRES_PASSWORD=*|SFM_SECRET_KEY=*|\
      COMPOSE_PROFILES=*|SFM_DOMAIN=*|SFM_ACME_EMAIL=*)
        settings+=("$line")
        ;;
    esac
  done <"$repo_root/infra/compose/prod/.env.example"
  check_with "${settings[@]}"
  assert_eq "$code" 1 "exit code"
  assert_contains "$out" \
    "ERROR SFM_VERSION: is empty. Fix: set it to the release you install, for example 1.0.0" \
    "empty version"
  assert_contains "$out" \
    "ERROR SFM_POSTGRES_PASSWORD: is empty. Fix: generate one with: head -c 24 /dev/urandom" \
    "empty password"
  assert_contains "$out" \
    "ERROR SFM_SECRET_KEY: is empty. Fix: generate one with: head -c 32 /dev/urandom | base64" \
    "empty key"
  assert_contains "$out" "ERROR SFM_DOMAIN: is empty" "missing TLS domain"
  assert_contains "$out" "ERROR SFM_ACME_EMAIL: is not an e-mail address" "missing TLS email"
  assert_contains "$out" "prod-check: 5 error(s). Nothing was started." "summary"
}

test_rejects_placeholders_and_weak_secrets() {
  check_with SFM_POSTGRES_PASSWORD=CHANGE-ME
  assert_contains "$out" \
    "ERROR SFM_POSTGRES_PASSWORD: is a placeholder or a well-known default" \
    "placeholder password"
  check_with SFM_POSTGRES_PASSWORD=Short-1
  assert_contains "$out" \
    "ERROR SFM_POSTGRES_PASSWORD: is shorter than 16 characters" \
    "short password"
  check_with "SFM_POSTGRES_PASSWORD=has/slash:and@at-sign-123"
  assert_contains "$out" \
    "ERROR SFM_POSTGRES_PASSWORD: has characters other than letters, digits, - and _" \
    "password charset"
  check_with SFM_SECRET_KEY=change-me
  assert_contains "$out" \
    "ERROR SFM_SECRET_KEY: is a placeholder or a well-known default" \
    "placeholder key"
  check_with SFM_SECRET_KEY=dG9vLXNob3J0
  assert_contains "$out" "ERROR SFM_SECRET_KEY: is not 32 bytes encoded in base64" "short key"
  check_with SFM_SECRET_KEY="!$good_key"
  assert_contains "$out" "ERROR SFM_SECRET_KEY: is not 32 bytes encoded in base64" "invalid base64"
  check_with SFM_SECRET_KEY=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=
  assert_contains "$out" "ERROR SFM_SECRET_KEY: is not random" "all-zero key"
  assert_eq "$code" 1 "exit code"
}

test_never_prints_a_secret() {
  check_with SFM_POSTGRES_PASSWORD=has/slash:and@at-sign-123 SFM_SECRET_KEY=dG9vLXNob3J0
  assert_not_contains "$out" "has/slash" "password value"
  assert_not_contains "$out" "dG9vLXNob3J0" "key value"
  check_with
  assert_not_contains "$out" "$good_pw" "valid password value"
  assert_not_contains "$out" "$good_key" "valid key value"
}

test_version_must_be_a_release_number() {
  for bad in latest LATEST v1.0.0 1.0 main; do
    check_with "SFM_VERSION=$bad"
    assert_eq "$code" 1 "exit code for '$bad'"
    assert_contains "$out" "ERROR SFM_VERSION: " "version '$bad'"
  done
  check_with SFM_VERSION=latest
  assert_contains "$out" \
    "ERROR SFM_VERSION: is 'latest', which makes upgrades and rollbacks unpredictable" \
    "latest"
  check_with SFM_VERSION=1.2.0-rc.1
  assert_eq "$code" 0 "pre-release"
}

test_requires_exactly_one_network_mode() {
  check_with COMPOSE_PROFILES=qdrant
  assert_contains "$out" \
    "ERROR COMPOSE_PROFILES: must name exactly one network mode (found 0)" \
    "no mode"
  check_with COMPOSE_PROFILES=http,tls-auto,qdrant
  assert_contains "$out" \
    "ERROR COMPOSE_PROFILES: must name exactly one network mode (found 2)" \
    "two modes"
  check_with COMPOSE_PROFILES=http,qdrnt
  assert_contains "$out" "ERROR COMPOSE_PROFILES: has an unknown profile 'qdrnt'" "typo"
  assert_eq "$code" 1 "exit code"
}

test_tls_auto_requires_a_public_domain_and_an_email() {
  check_with COMPOSE_PROFILES=tls-auto,qdrant SFM_DOMAIN=files.example.org \
    SFM_ACME_EMAIL=ops@syvoray.org
  assert_eq "$code" 0 "valid tls-auto"
  for bad in "" nas.local 192.168.1.10 localhost sfm.internal files.lan nodots; do
    check_with COMPOSE_PROFILES=tls-auto,qdrant "SFM_DOMAIN=$bad" SFM_ACME_EMAIL=ops@syvoray.org
    assert_eq "$code" 1 "exit code for domain '$bad'"
    assert_contains "$out" "ERROR SFM_DOMAIN: " "domain '$bad'"
  done
  check_with COMPOSE_PROFILES=tls-auto,qdrant SFM_DOMAIN=nas.local SFM_ACME_EMAIL=ops@syvoray.org
  assert_contains "$out" "Fix: use a public name, or switch to tls-provided or http" "domain fix"
  check_with COMPOSE_PROFILES=tls-auto,qdrant SFM_DOMAIN=files.example.org SFM_ACME_EMAIL=
  assert_contains "$out" "ERROR SFM_ACME_EMAIL: is not an e-mail address" "missing email"
  check_with COMPOSE_PROFILES=tls-auto,qdrant SFM_DOMAIN=files.example.org \
    SFM_ACME_EMAIL=admin@example.com
  assert_contains "$out" "ERROR SFM_ACME_EMAIL: uses an example domain" "example email"
  check_with COMPOSE_PROFILES=tls-auto,qdrant SFM_DOMAIN=files.example.org \
    SFM_ACME_EMAIL=ops@syvoray.org SFM_HTTP_PORT=8080 SFM_HTTPS_PORT=8443
  assert_eq "$code" 0 "other ports only warn"
  assert_contains "$out" \
    "WARN  SFM_HTTPS_PORT: neither port 80 nor 443 is published" \
    "ports warning"
}

make_cert() { # dir common-name days [subject-alt-name]
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days "$3" \
    -subj "/CN=$2" -addext "subjectAltName=${4:-DNS:$2}" \
    -keyout "$1/key.pem" -out "$1/cert.pem" 2>/dev/null
}

test_tls_provided_checks_the_certificate_files() {
  local d="$sandbox/t/certs" o="$sandbox/t/other"
  mkdir -p "$d" "$o"
  make_cert "$d" files.example.org 2
  make_cert "$o" files.example.org 2
  local tls=("COMPOSE_PROFILES=tls-provided,qdrant" "SFM_DOMAIN=files.example.org")

  check_with "${tls[@]}" "SFM_CHECK_CERT_FILE=$d/cert.pem" "SFM_CHECK_KEY_FILE=$d/key.pem"
  assert_eq "$code" 0 "valid pair"

  check_with "${tls[@]}" SFM_CHECK_CERT_FILE=/dev/null SFM_CHECK_KEY_FILE=/dev/null
  assert_eq "$code" 1 "unset files"
  assert_contains "$out" \
    "ERROR SFM_TLS_CERT_FILE: is unset, empty or not a PEM certificate" \
    "cert unset"
  assert_contains "$out" \
    "ERROR SFM_TLS_KEY_FILE: is unset, empty or not a PEM private key" \
    "key unset"

  check_with "${tls[@]}" "SFM_CHECK_CERT_FILE=$d/cert.pem" "SFM_CHECK_KEY_FILE=$o/key.pem"
  assert_contains "$out" \
    "ERROR SFM_TLS_KEY_FILE: does not belong to the certificate in SFM_TLS_CERT_FILE" \
    "mismatched pair"

  printf '%s\n' '-----BEGIN ENCRYPTED PRIVATE KEY-----' MIIB \
    '-----END ENCRYPTED PRIVATE KEY-----' >"$sandbox/t/enc.pem"
  check_with "${tls[@]}" "SFM_CHECK_CERT_FILE=$d/cert.pem" "SFM_CHECK_KEY_FILE=$sandbox/t/enc.pem"
  assert_contains "$out" "ERROR SFM_TLS_KEY_FILE: is protected by a passphrase" "encrypted key"

  check_with "${tls[@]}" SFM_DOMAIN= \
    "SFM_CHECK_CERT_FILE=$d/cert.pem" "SFM_CHECK_KEY_FILE=$d/key.pem"
  assert_contains "$out" "ERROR SFM_DOMAIN: is empty" "domain"
}

test_tls_provided_requires_the_certificate_to_cover_the_address() {
  local help
  help="$(openssl x509 -help 2>&1)" || true
  case "$help" in
    *-checkhost*-checkip*|*-checkip*-checkhost*) ;;
    *) return 0 ;;
  esac
  local cert_file="$sandbox/t/cert.pem" key_file="$sandbox/t/key.pem"
  local tls=("COMPOSE_PROFILES=tls-provided,qdrant"
    "SFM_CHECK_CERT_FILE=$cert_file" "SFM_CHECK_KEY_FILE=$key_file")
  make_cert "$sandbox/t" files.example.org 2 \
    'DNS:files.example.org,IP:192.0.2.10,IP:2001:db8::10'
  local address
  for address in files.example.org 192.0.2.10 '[2001:db8::10]'; do
    check_with "${tls[@]}" "SFM_DOMAIN=$address"
    assert_eq "$code" 0 "matching certificate for $address"
  done
  for address in other.example.org 192.0.2.11 '[2001:db8::11]'; do
    check_with "${tls[@]}" "SFM_DOMAIN=$address"
    assert_eq "$code" 1 "mismatched certificate for $address"
    assert_contains "$out" "ERROR SFM_TLS_CERT_FILE: does not cover SFM_DOMAIN" "mismatch detail"
    assert_not_contains "$out" "${address//[\[\]]/}" "the certificate check does not print the host"
  done

  # Keep the real OpenSSL diagnostic and reproduce the successful exit status of 3.0.
  local shim="$sandbox/t/bin"
  mkdir -p "$shim"
  {
    printf '%s\n' '#!/usr/bin/env bash'
    printf 'real_openssl=%q\n' "$(command -v openssl)"
    cat <<'EOF'
case " $* " in
  *' -checkhost '*) "$real_openssl" "$@" || : ;;
  *) exec "$real_openssl" "$@" ;;
esac
EOF
  } >"$shim/openssl"
  chmod +x "$shim/openssl"
  PATH="$shim:$PATH" check_with "${tls[@]}" SFM_DOMAIN=other.example.org
  assert_eq "$code" 1 "successful exit with a mismatched certificate"
  assert_contains "$out" "ERROR SFM_TLS_CERT_FILE: does not cover SFM_DOMAIN" "mismatch detail"
}

test_tls_provided_accepts_a_pem_fullchain() {
  local certs="$sandbox/t"
  openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 2 \
    -subj '/CN=SFM test CA' -addext 'basicConstraints=critical,CA:TRUE' \
    -keyout "$certs/ca.key" -out "$certs/ca.pem" 2>/dev/null
  openssl req -new -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes \
    -subj '/CN=SFM test leaf' -keyout "$certs/leaf.key" -out "$certs/leaf.csr" 2>/dev/null
  printf '%s\n' 'subjectAltName=DNS:files.example.org' >"$certs/leaf.ext"
  openssl x509 -req -in "$certs/leaf.csr" -CA "$certs/ca.pem" -CAkey "$certs/ca.key" \
    -set_serial 1 -days 2 -extfile "$certs/leaf.ext" -out "$certs/leaf.pem" 2>/dev/null
  cat "$certs/leaf.pem" "$certs/ca.pem" >"$certs/fullchain.pem"
  check_with COMPOSE_PROFILES=tls-provided,qdrant SFM_DOMAIN=files.example.org \
    "SFM_CHECK_CERT_FILE=$certs/fullchain.pem" "SFM_CHECK_KEY_FILE=$certs/leaf.key"
  assert_eq "$code" 0 "matching PEM fullchain and private key"
  assert_eq "$out" 'prod-check: OK' "certificate verification is silent"
}

test_vector_database_is_bundled_or_external_never_both() {
  check_with COMPOSE_PROFILES=http
  assert_contains "$out" \
    "ERROR SFM_QDRANT_URL: is empty and the bundled vector database is not enabled" \
    "neither"
  check_with COMPOSE_PROFILES=http SFM_QDRANT_URL=qdrant.lan:65536
  assert_eq "$code" 1 "out of range port"
  assert_contains "$out" "ERROR SFM_QDRANT_URL: is not host:port" "invalid port"
  check_with COMPOSE_PROFILES=http SFM_QDRANT_URL='[2001:db8::1]:6334'
  assert_eq "$code" 0 "bracketed IPv6"
  check_with COMPOSE_PROFILES=http,qdrant SFM_QDRANT_URL=10.0.0.5:6334
  assert_contains "$out" \
    "ERROR SFM_QDRANT_URL: is set while the bundled vector database is enabled" \
    "both"
  check_with COMPOSE_PROFILES=http SFM_QDRANT_URL=http://10.0.0.5:6334
  assert_contains "$out" "ERROR SFM_QDRANT_URL: is not host:port" "scheme"
  check_with COMPOSE_PROFILES=http SFM_QDRANT_URL=qdrant.lan:6334
  assert_eq "$code" 0 "external without key is allowed"
  assert_contains "$out" "WARN  SFM_QDRANT_API_KEY: is empty" "external without key warns"
  check_with COMPOSE_PROFILES=http SFM_QDRANT_URL=10.0.0.5:6334 \
    SFM_QDRANT_API_KEY=k SFM_QDRANT_PREFIX=Bad-Prefix
  assert_contains "$out" "ERROR SFM_QDRANT_PREFIX: must start with a lowercase letter" "prefix"
}

test_unknown_arguments_are_usage_errors() {
  run_script "$check" --unsupported
  assert_eq "$code" 2 "usage exit code"
  assert_contains "$out" "Usage: prod-check.sh [--key-check]" "usage"
}

test_key_check_prints_a_fingerprint_not_the_key() {
  set +e
  a="$(env -i PATH="$PATH" SFM_SECRET_KEY="$good_key" bash "$check" --key-check)"
  b="$(env -i PATH="$PATH" SFM_SECRET_KEY="AAAA$good_key" bash "$check" --key-check)"
  set -e
  assert_eq "$a" dcd3d4a65144096d "known key fingerprint"
  [ "$a" != "$b" ] || fail "different keys must have different fingerprints"
  assert_not_contains "$a" "$good_key" "key value"
  set +e
  env -i PATH="$PATH" bash "$check" --key-check >/dev/null 2>&1
  code=$?
  set -e
  assert_eq "$code" 1 "empty key"
}

run_tests
