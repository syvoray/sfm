#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Policy tests of the production Compose file. They render it with "docker compose config"
# (no Docker daemon needed) for each network mode and check the rendered JSON with jq.
set -euo pipefail
# shellcheck source=testlib.sh
. "$(dirname "$0")/testlib.sh"

prod_dir="$repo_root/infra/compose/prod"
dev_file="$repo_root/infra/compose/docker-compose.yml"
long_running='["postgres","qdrant","tika","server","worker",
  "proxy-http","proxy-tls-provided","proxy-tls-auto"]'

# make_env VAR=value... copies .env.example to $sandbox/t/.env with the required values
# filled in and the given ones replaced or added.
make_env() {
  local f="$sandbox/t/.env" kv
  cp "$prod_dir/.env.example" "$f"
  for kv in SFM_VERSION=1.2.3 SFM_POSTGRES_PASSWORD=Zq7-fK2_mX9pL4vT8sWb \
    "SFM_SECRET_KEY=$(head -c 32 /dev/urandom | base64)" "$@"; do
    grep -v "^${kv%%=*}=" "$f" >"$f.tmp" || true
    printf '%s\n' "$kv" >>"$f.tmp"
    mv "$f.tmp" "$f"
  done
}

# render prints the rendered configuration as JSON for the current $sandbox/t/.env.
render() {
  docker compose -p sfm-test -f "$prod_dir/docker-compose.yml" --env-file "$sandbox/t/.env" \
    config --format json
}

services_of() { render | jq -c '.services | keys'; }

test_template_defaults_to_tls_on_loopback() {
  make_env
  local json
  json="$(render)"
  assert_eq "$(jq -c '[.services | keys[] | select(startswith("proxy-"))]' <<<"$json")" \
    '["proxy-tls-auto"]' "default network mode"
  assert_eq "$(jq -r '.services | has("qdrant")' <<<"$json")" true "default vector database"
  assert_eq "$(jq -c '[.services["proxy-tls-auto"].ports[].host_ip] | unique' <<<"$json")" \
    '["127.0.0.1"]' "default proxy bind address"
}

test_each_network_mode_runs_exactly_its_proxy() {
  make_env COMPOSE_PROFILES=http,qdrant
  assert_eq "$(services_of)" \
    '["postgres","preflight","proxy-http","qdrant","server","tika","worker"]' "http"
  make_env COMPOSE_PROFILES=tls-provided SFM_QDRANT_URL=10.0.0.5:6334 SFM_DOMAIN=files.example.org \
    SFM_TLS_CERT_FILE=/etc/ssl/sfm/cert.pem SFM_TLS_KEY_FILE=/etc/ssl/sfm/key.pem
  assert_eq "$(services_of)" \
    '["postgres","preflight","proxy-tls-provided","server","tika","worker"]' "tls-provided"
  make_env COMPOSE_PROFILES=tls-auto,qdrant SFM_DOMAIN=files.example.org \
    SFM_ACME_EMAIL=ops@syvoray.org
  assert_eq "$(services_of)" \
    '["postgres","preflight","proxy-tls-auto","qdrant","server","tika","worker"]' "tls-auto"
}

test_every_service_waits_for_preflight() {
  make_env COMPOSE_PROFILES=http,qdrant
  local missing
  missing="$(render | jq -r '.services | to_entries[] | select(.key != "preflight")
    | select(.value.depends_on.preflight.condition != "service_completed_successfully") | .key')"
  assert_eq "$missing" "" "services that do not wait for preflight"
}

test_long_running_services_restart_rotate_logs_and_have_limits() {
  for mode in http,qdrant tls-auto,qdrant; do
    make_env "COMPOSE_PROFILES=$mode" SFM_DOMAIN=files.example.org SFM_ACME_EMAIL=ops@syvoray.org
    local bad
    bad="$(render | jq -r --argjson lr "$long_running" '.services | to_entries[]
      | select(.key as $k | $lr | index($k)) | .key as $k | .value
      | select(.restart != "unless-stopped" or .logging.driver != "json-file"
               or .logging.options["max-size"] != "10m" or .logging.options["max-file"] != "5"
               or (.deploy.resources.limits.memory // "") == ""
               or (.deploy.resources.limits.pids // 0) == 0
               or ((.security_opt // []) | index("no-new-privileges:true")) == null)
      | $k')"
    assert_eq "$bad" "" \
      "services without restart policy, log rotation, limits or no-new-privileges ($mode)"
  done
}

test_health_checks() {
  make_env COMPOSE_PROFILES=http,qdrant
  local json
  json="$(render)"
  for s in postgres qdrant tika server worker proxy-http; do
    [ "$(jq -r --arg s "$s" '.services[$s].healthcheck.test | length' <<<"$json")" -gt 0 ] ||
      fail "$s has no health check"
  done
  assert_eq "$(jq -r '.services.server.healthcheck.test | join(" ")' <<<"$json")" \
    "CMD /usr/local/bin/sfm healthcheck" "server check"
  # The worker answers /healthz on its metrics listener, 503 once the queue heartbeat is a
  # minute old.
  assert_eq "$(jq -r '.services.worker.healthcheck.test | join(" ")' <<<"$json")" \
    "CMD /usr/local/bin/sfm healthcheck --metrics" "worker check"
}

test_only_the_proxy_is_reachable_from_the_network() {
  for mode in "http,qdrant" "tls-auto,qdrant"; do
    make_env "COMPOSE_PROFILES=$mode" SFM_DOMAIN=files.example.org \
      SFM_ACME_EMAIL=ops@syvoray.org SFM_BIND_ADDR=
    local json public
    json="$(render)"
    public="$(jq -r '.services | to_entries[] | .key as $k | (.value.ports // [])[]
      | select(.host_ip != "127.0.0.1") | $k' <<<"$json" | sort -u)"
    case "$mode" in
      http*) assert_eq "$public" "proxy-http" "public ports ($mode)" ;;
      tls-auto*) assert_eq "$public" "proxy-tls-auto" "public ports ($mode)" ;;
    esac
    for s in postgres qdrant tika preflight; do
      assert_eq "$(jq -r --arg s "$s" '.services[$s].ports // [] | length' <<<"$json")" \
        0 "$s publishes a port"
    done
    assert_eq "$(jq -r '[.services.server.ports[] | "\(.host_ip):\(.published)->\(.target)"]
      | join(",")' <<<"$json")" \
      "127.0.0.1:9090->9090" "server metrics only on loopback"
    assert_eq "$(jq -r '[.services.worker.ports[] | "\(.host_ip):\(.published)->\(.target)"]
      | join(",")' <<<"$json")" \
      "127.0.0.1:9091->9090" "worker metrics only on loopback"
  done
}

test_data_stores_sit_on_internal_networks() {
  make_env COMPOSE_PROFILES=http,qdrant
  local json
  json="$(render)"
  assert_eq "$(jq -r '.networks.backend.internal' <<<"$json")" true "backend is internal"
  assert_eq "$(jq -r '.networks.extract.internal' <<<"$json")" true "extract is internal"
  assert_eq "$(jq -r '.services.postgres.networks | keys | join(",")' <<<"$json")" \
    backend "postgres networks"
  assert_eq "$(jq -r '.services.qdrant.networks | keys | join(",")' <<<"$json")" \
    backend "qdrant networks"
  assert_eq "$(jq -r '.services.tika.networks | keys | join(",")' <<<"$json")" \
    extract "tika networks"
  assert_eq "$(jq -r '.services["proxy-http"].networks | keys | join(",")' <<<"$json")" \
    edge "proxy networks"
  assert_eq "$(jq -r '.services.preflight.network_mode' <<<"$json")" none "preflight has no network"
}

test_server_believes_forwarded_headers_only_from_the_edge_network() {
  make_env COMPOSE_PROFILES=http,qdrant
  local json
  json="$(render)"
  assert_eq "$(jq -r '.networks.edge.ipam.config[0].subnet' <<<"$json")" \
    172.31.255.0/24 "edge subnet"
  assert_eq "$(jq -r '.services.server.environment.SFM_TRUSTED_PROXIES' <<<"$json")" \
    172.31.255.0/24 "server trusts the edge network"
  assert_eq "$(jq -r '.services["proxy-http"].environment
    | has("SFM_TRUSTED_PROXIES")' <<<"$json")" false "the proxy reads SFM_PROXY_TRUSTED_PROXIES"
  make_env COMPOSE_PROFILES=http,qdrant SFM_EDGE_SUBNET=10.89.7.0/24 \
    SFM_PROXY_TRUSTED_PROXIES=192.0.2.0/24
  json="$(render)"
  assert_eq "$(jq -r '"\(.networks.edge.ipam.config[0].subnet) \(
    .services.server.environment.SFM_TRUSTED_PROXIES)"' <<<"$json")" \
    "10.89.7.0/24 10.89.7.0/24" "subnet and trust move together"
  assert_eq "$(jq -r '.services["proxy-http"].environment.SFM_PROXY_TRUSTED_PROXIES' <<<"$json")" \
    192.0.2.0/24 "outer proxy"
}

test_external_vector_database() {
  make_env COMPOSE_PROFILES=http SFM_QDRANT_URL=10.0.0.5:6334 SFM_QDRANT_API_KEY=k1 \
    SFM_QDRANT_PREFIX=sfm_home SFM_QDRANT_TLS=true
  local json
  json="$(render)"
  assert_eq "$(jq -r '.services.qdrant // "absent"' <<<"$json")" absent "bundled qdrant"
  assert_eq "$(jq -r '.services.server.environment
    | "\(.SFM_QDRANT_URL) \(.SFM_QDRANT_API_KEY) \(.SFM_QDRANT_PREFIX) \(.SFM_QDRANT_TLS)"' \
    <<<"$json")" \
    "10.0.0.5:6334 k1 sfm_home true" "server settings"
  assert_eq "$(jq -r '.services.server.depends_on.qdrant.required' <<<"$json")" \
    false "qdrant is optional"
}

# config/ai.env holds the variables an AI bootstrap file names (docs/ai/bootstrap.md). The test
# renders a copy of the production directory, so it never writes into the repository.
test_ai_bootstrap_variables_reach_server_and_worker() {
  make_env COMPOSE_PROFILES=http,qdrant
  cp -R "$prod_dir" "$sandbox/t/prod"
  rm -f "$sandbox/t/prod/config/ai.env"
  local copy="$sandbox/t/prod/docker-compose.yml" json
  json="$(docker compose -p sfm-test -f "$copy" --env-file "$sandbox/t/.env" config --format json)"
  assert_eq "$(jq -r '.services.server.environment.AI_HOST' <<<"$json")" \
    null "without config/ai.env"
  printf '%s\n' AI_HOST=192.0.2.20 OPENROUTER_API_KEY=sk-test SFM_DATA_DIR=/tmp/elsewhere \
    >"$sandbox/t/prod/config/ai.env"
  json="$(docker compose -p sfm-test -f "$copy" --env-file "$sandbox/t/.env" config --format json)"
  for s in server worker; do
    assert_eq "$(jq -r --arg s "$s" '.services[$s].environment
      | "\(.AI_HOST) \(.OPENROUTER_API_KEY) \(.SFM_DATA_DIR)"' <<<"$json")" \
      "192.0.2.20 sk-test /var/lib/sfm" "config/ai.env in $s, without overriding the stack"
  done
}

test_template_needs_a_version() {
  cp "$prod_dir/.env.example" "$sandbox/t/.env"
  set +e
  out="$(render 2>&1)"
  code=$?
  set -e
  [ "$code" -ne 0 ] || fail "rendering the template as is must fail"
  assert_contains "$out" "set SFM_VERSION in .env to a release such as 1.0.0" "message"
}

test_images_match_the_development_stack() {
  make_env COMPOSE_PROFILES=http,qdrant
  local prod dev
  prod="$(render)"
  dev="$(docker compose -p sfm-test-dev -f "$dev_file" \
    --env-file "$repo_root/infra/compose/.env.example" config --format json)"
  for s in postgres qdrant tika; do
    assert_eq "$(jq -r --arg s "$s" '.services[$s].image' <<<"$prod")" \
      "$(jq -r --arg s "$s" '.services[$s].image' <<<"$dev")" "image of $s"
  done
  for s in server worker; do
    local missing
    missing="$(jq -r --arg s "$s" \
      --argjson p "$(jq --arg s "$s" '.services[$s].environment | keys' <<<"$prod")" \
      '.services[$s].environment | keys[] | select(startswith("SFM_"))
      | select(. as $k | $p | index($k) | not)' <<<"$dev")"
    assert_eq "$missing" "" "variables the development $s gets and the production $s does not"
    assert_eq "$(jq -c --arg s "$s" '[.services[$s].volumes[]
      | select(.target == "/import") | {type, read_only}]' <<<"$prod")" \
      '[{"type":"bind","read_only":true}]' "the import folder in $s (sfm admin import)"
  done
  assert_eq "$(jq -c '.services.worker.command' <<<"$prod")" \
    "$(jq -c '.services.worker.command' <<<"$dev")" "worker command"
  assert_eq "$(jq -c '.services.worker.healthcheck.test' <<<"$prod")" \
    "$(jq -c '.services.worker.healthcheck.test' <<<"$dev")" "worker health check"
}

run_tests
