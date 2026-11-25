#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Checks the three proxy configurations with Caddy's own validate and adapt commands, in
# throwaway containers of the image the production stack runs. Needs Docker.
set -euo pipefail
# shellcheck source=testlib.sh
. "$(dirname "$0")/testlib.sh"

caddy_image=caddy:2.11.9-alpine
caddy_dir="$repo_root/infra/compose/prod/caddy"
[ -f "$caddy_dir/common.caddy" ] || fail "missing $caddy_dir/common.caddy"

mkdir -p "$sandbox/certs"
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 2 \
  -subj "/CN=files.example.org" -addext "subjectAltName=DNS:files.example.org" \
  -keyout "$sandbox/certs/key.pem" -out "$sandbox/certs/cert.pem" 2>/dev/null

# caddy_run MODE COMMAND [docker run options...] runs caddy COMMAND on MODE.Caddyfile.
caddy_run() {
  local mode="$1" cmd="$2"
  shift 2
  docker run --rm --name "sfm-test-caddy-$$" --network none \
    -v "$caddy_dir:/etc/caddy:ro" -v "$sandbox/certs:/certs:ro" \
    -e SFM_DOMAIN=files.example.org -e SFM_ACME_EMAIL=ops@example.org "$@" \
    "$caddy_image" caddy "$cmd" --config "/etc/caddy/$mode.Caddyfile" --adapter caddyfile
}

# adapt MODE [docker run options...] prints the JSON configuration Caddy derives from MODE.
adapt() {
  local json
  json="$(caddy_run "$1" adapt "${@:2}" 2>"$sandbox/t/adapt.err")" || {
    cat "$sandbox/t/adapt.err" >&2
    fail "caddy adapt $1"
  }
  printf '%s\n' "$json"
}

test_every_mode_is_valid() {
  local m out
  for m in http tls-provided tls-auto; do
    out="$(caddy_run "$m" validate 2>&1)" || fail "caddy validate $m: $out"
    assert_contains "$out" "Valid configuration" "$m"
  done
}

test_admin_api_is_off_and_everything_goes_to_the_server() {
  local m json upstream headers
  for m in http tls-provided tls-auto; do
    json="$(adapt "$m")"
    assert_eq "$(jq -r '.admin.disabled' <<<"$json")" true "$m: admin API"
    assert_eq "$(jq -r '.admin.config.persist' <<<"$json")" false "$m: config persistence"
    upstream="$(jq -c '[.. | objects | select(.handler? == "reverse_proxy")]' <<<"$json")"
    assert_eq "$(jq -c '[.[].upstreams[].dial]' <<<"$upstream")" \
      '["server:8080"]' "$m: upstream"
    jq -e 'all(.[]; (.request_buffers // 0) == 0 and (.response_buffers // 0) == 0)' \
      <<<"$upstream" >/dev/null || fail "$m: reverse proxy buffers traffic"
    jq -e 'all(.. | objects; .handler? != "request_body")' <<<"$json" >/dev/null ||
      fail "$m: proxy limits the request body"
    jq -e 'all(.. | objects; .handler? != "encode")' <<<"$json" >/dev/null ||
      fail "$m: proxy compresses responses"
    headers="$(jq -c '[.. | objects | select(.handler? == "headers") | .response]' <<<"$json")"
    assert_eq "$(jq -c '[.[].delete[]?] | sort' <<<"$headers")" \
      '["Server","Via"]' "$m: headers removed from responses"
    assert_eq "$(jq -c '[.[].set["X-Content-Type-Options"][]?]' <<<"$headers")" \
      '["nosniff"]' "$m: content sniffing"
    assert_eq "$(jq -c '[.[].set["Referrer-Policy"][]?]' <<<"$headers")" \
      '["no-referrer"]' "$m: referrer policy"
    assert_eq "$(jq -c '[.apps.http.servers[].listen[] | select(endswith(":2020"))]' <<<"$json")" \
      '["127.0.0.1:2020"]' "$m: loopback health listener"
    assert_eq "$(jq -c '[.apps.http.servers[] | select(.listen == ["127.0.0.1:2020"]) |
      .. | objects | select(.handler? == "static_response") | .status_code]' <<<"$json")" \
      '[200]' "$m: health status"
  done
}

test_http_mode_has_no_tls() {
  local json
  json="$(adapt http)"
  assert_eq "$(jq -r '.apps.tls // "none"' <<<"$json")" none "tls app"
  assert_eq "$(jq -c '[.apps.http.servers[].listen[]] | sort' <<<"$json")" \
    '["127.0.0.1:2020",":80"]' "http listeners"
  assert_eq "$(jq -c '[.apps.http.servers[].automatic_https.disable]' <<<"$json")" \
    '[true,true]' "automatic HTTPS"
}

test_tls_provided_makes_no_outbound_calls() {
  local json certs
  json="$(adapt tls-provided)"
  assert_eq "$(jq -r '.apps.tls.disable_ocsp_stapling' <<<"$json")" true "OCSP stapling"
  assert_eq "$(jq -r '.apps.http.servers[] | select(.listen == [":443"]) |
    .automatic_https.disable_certificates' <<<"$json")" true "certificate automation"
  certs="$(jq -c '.apps.tls.certificates.load_files' <<<"$json")"
  assert_eq "$(jq -r '.[0].certificate' <<<"$certs")" /certs/cert.pem "certificate"
  assert_eq "$(jq -r '.[0].key' <<<"$certs")" /certs/key.pem "key"
  assert_eq "$(jq -c '[.. | objects | .issuers? // empty] | length' <<<"$json")" \
    0 "certificate issuers"
}

test_tls_auto_talks_to_one_ca() {
  local json
  json="$(adapt tls-auto)"
  assert_eq "$(jq -r '.apps.tls.disable_ocsp_stapling' <<<"$json")" true "OCSP stapling"
  assert_eq "$(jq -r '.apps.tls.automation.policies[].issuers[] | [.module, .ca, .email] |
    join(" ")' <<<"$json")" \
    'acme https://acme-v02.api.letsencrypt.org/directory ops@example.org' "issuer"
  json="$(adapt tls-auto -e SFM_ACME_CA=https://acme.example.org/directory)"
  assert_eq "$(jq -r '.apps.tls.automation.policies[0].issuers[0].ca' <<<"$json")" \
    https://acme.example.org/directory "SFM_ACME_CA"
}

test_tls_modes_send_hsts_and_rewrite_http_locations() {
  local m json
  for m in tls-provided tls-auto; do
    json="$(adapt "$m" -e SFM_DOMAIN=second.example.org)"
    assert_eq "$(jq -c '[.apps.http.servers[] | select(.listen == [":443"]) |
      .routes[].match[].host[]]' <<<"$json")" '["second.example.org"]' "$m: SFM_DOMAIN"
    assert_eq "$(jq -c '[.. | objects | .set?["Strict-Transport-Security"]? // empty | .[]]' \
      <<<"$json")" '["max-age=31536000"]' "$m: HSTS"
    assert_eq "$(jq -c '[.. | objects | select(.deferred? == true) | .replace?.Location[]? |
      select(.search_regexp == "^http://" and .replace == "https://")] | length' <<<"$json")" \
      1 "$m rewrites HTTP locations after the upstream responds"
    assert_eq "$(jq -c '[.apps.http.servers[] | select(.listen == [":443"]) | .protocols]' \
      <<<"$json")" '[["h1","h2"]]' "$m: no HTTP/3"
  done
}

test_trusted_proxies_come_from_the_environment() {
  local m json filter
  filter='[.apps.http.servers[].trusted_proxies.ranges] | unique'
  for m in http tls-provided tls-auto; do
    json="$(adapt "$m")"
    assert_eq "$(jq -c "$filter" <<<"$json")" '[["127.0.0.1/32"]]' "$m: default"
    json="$(adapt "$m" -e "SFM_PROXY_TRUSTED_PROXIES=10.0.0.0/8 192.168.0.0/16")"
    assert_eq "$(jq -c "$filter" <<<"$json")" \
      '[["10.0.0.0/8","192.168.0.0/16"]]' "$m: two ranges"
    assert_eq "$(jq -c '[.apps.http.servers[].trusted_proxies_strict] | unique' <<<"$json")" \
      '[1]' "$m: read the chain from the trusted peer backwards"
    assert_eq "$(jq -c '[.. | objects | select(.handler? == "reverse_proxy") |
      .headers.request.set["X-Forwarded-For"][]?]' <<<"$json")" \
      '["{http.vars.client_ip}"]' "$m: pass the resolved client IP to SFM"
  done
}

run_tests
