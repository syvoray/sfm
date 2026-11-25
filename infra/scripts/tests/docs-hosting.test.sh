#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Structure checks of docs/hosting: the pages exist, links resolve, every setting of the
# environment template is documented, and the facts other files point at are there.
set -euo pipefail
# shellcheck source=testlib.sh
. "$(dirname "$0")/testlib.sh"

docs="${SFM_DOCS_DIR:-$repo_root/docs/hosting}"
env_template="${SFM_ENV_TEMPLATE:-$repo_root/infra/compose/prod/.env.example}"

pages="README.md install.md network.md configuration.md vector-database.md operations.md
  backup-restore.md upgrade.md ai-recipes.md privacy.md sizing.md troubleshooting.md
  security-checklist.md"

# require_lines FILE LINE... fails unless FILE has each LINE exactly.
require_lines() {
  local f="$docs/$1" l
  shift
  for l in "$@"; do
    grep -qxF -- "$l" "$f" || fail "$f has no line: $l"
  done
}

# require_text FILE TEXT... fails unless FILE contains each TEXT.
require_text() {
  local f="$docs/$1" t
  shift
  for t in "$@"; do
    grep -qF -- "$t" "$f" || fail "$f does not mention: $t"
  done
}

test_every_page_exists_and_the_index_links_to_it() {
  for p in $pages; do
    [ -s "$docs/$p" ] || fail "missing page docs/hosting/$p"
    [ "$p" = README.md ] || require_text README.md "]($p)"
  done
}

test_relative_links_resolve() {
  local f target
  for f in "$docs"/*.md; do
    for target in $(grep -oE '\]\([^)#]+' "$f" | sed 's/^](//' |
      grep -vE '^(https?|mailto):' || true); do
      [ -e "$(dirname "$f")/$target" ] || fail "$f links to $target, which does not exist"
    done
  done
}

test_every_setting_of_the_template_is_documented() {
  local v
  while IFS= read -r v; do
    require_text configuration.md "\`$v\`"
  done < <(sed -nE 's/^#?(SFM_[A-Z0-9_]+|COMPOSE_PROFILES)=.*/\1/p' "$env_template" | sort -u)
}

test_scripts_named_in_the_docs_exist() {
  local s
  while IFS= read -r s; do
    [ -f "$repo_root/$s" ] || fail "the docs name $s, which does not exist"
  done < <(grep -hoE 'infra/scripts/[a-z-]+\.sh' "$docs"/*.md | sort -u)
}

test_anchors_the_scripts_print_exist() {
  require_lines install.md "## Create the first administrator"
  require_lines upgrade.md "## Rollback"
}

test_network_modes() {
  require_lines network.md "## Mode http" "## Mode tls-provided" "## Mode tls-auto" \
    "## Behind another reverse proxy"
  require_text network.md "the only outbound call" "SFM_PROXY_TRUSTED_PROXIES" "ports 80 and 443"
}

test_examples_use_documentation_addresses() {
  if grep -rqE '192\.168\.[0-9]+\.[0-9]+' "$docs"; then
    fail 'use 192.0.2.x (RFC 5737) for example addresses in docs/hosting'
  fi
}

test_ai_recipes() {
  require_lines ai-recipes.md '## Reference (local Qwen)' '## Single machine' \
    '## Cloud only' '## Hybrid' '## No AI' '## Automated setup'
  require_text ai-recipes.md 'Qwen3.8-27B' 'Qwen3-Embedding-8B' 'Qwen3-Reranker-8B' \
    'Qwen3-ASR-1.7B' 'rerank via chat'
  require_text ai-recipes.md "\`vllm\`" "\`llamacpp\`" "\`ollama\`" "\`lmstudio\`" \
    "\`whispercpp\`" "\`openai-compatible\`" "\`openrouter\`" \
    '](../ai/bootstrap.md)' 'config/ai.env'
  require_lines install.md '## Configure AI'
  require_text install.md '](sizing.md)' '](ai-recipes.md)'
}

test_sizing_table_from_the_spec() {
  require_lines sizing.md '| 4096 | 16 GB | 4 GB |' '| 2048 | 8 GB | 2 GB |' \
    '| 1024 | 4 GB | 1 GB |'
  require_text sizing.md '200,000 files' '3 million chunks' 'SFM_MEM_QDRANT'
}

test_privacy_and_security() {
  require_text privacy.md 'SFM_AI_EXTERNAL=deny' 'SFM_AI_LOCAL_HOSTS' 'No telemetry' \
    'QDRANT__TELEMETRY_DISABLED' 'OCSP stapling is disabled in both TLS modes'
  [ "$(grep -c '^- \[ \] ' "$docs/security-checklist.md")" -ge 12 ] ||
    fail 'security-checklist.md needs at least 12 checkbox items'
}

test_troubleshooting_covers_the_messages_operators_see() {
  require_text troubleshooting.md \
    "didn't complete successfully" 'bind source path does not exist' 'port is already allocated' \
    'required variable SFM_VERSION is missing a value' 'is not empty' \
    'made with another SFM_SECRET_KEY' 'Restoring into an older release is not supported' \
    'does not match SHA256SUMS' 'embed_unavailable' 'rerank_unavailable' 'reindexing' \
    'dense_incomplete' 'OOMKilled' 'Pool overlaps'
}

run_tests
