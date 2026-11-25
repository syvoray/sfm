#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Renders every recipe of the kit with `docker compose config`, which never contacts a daemon:
# each variant with a complete synthetic host file, then each function that a host file assigns.
# Usage: validate-recipes.sh [HOST_FILE...]   (default: hosts/example.env)
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
kit="$(cd "$here/.." && pwd)"
# shellcheck source=infra/models/scripts/lib.sh
. "$here/lib.sh"
need docker

synthetic="$(mktemp)"
trap 'rm -f "$synthetic"' EXIT
cat >"$synthetic" <<'VARS'
SFM_MODELS_DIR=/srv/sfm/models
SFM_VIDEO_GID=44
SFM_RENDER_GID=110
SFM_CHAT_MODEL=chat-model
SFM_CHAT_MMPROJ=chat-mmproj.gguf
SFM_CHAT_NAME=chat
SFM_EMBED_MODEL=embed-model
SFM_EMBED_NAME=embed
SFM_RERANK_MODEL=rerank-model
SFM_RERANK_NAME=rerank
SFM_ASR_MODEL=asr-model
SFM_ASR_MMPROJ=asr-mmproj.gguf
SFM_ASR_NAME=asr
VARS

failed=0
# render RECIPE VARIANT HOST_FILE LABEL: one line per rendering; a failure marks the run, never stops it.
render() {
  local out
  if out="$(without_sfm_env docker compose -f "$kit/$1" --env-file "$3" --profile "$2" config -q 2>&1)"; then
    echo "ok   $1 [$2] $4"
  else
    echo "FAIL $1 [$2] $4: $(printf '%s' "$out" | tr '\n' ' ')"
    failed=1
  fi
}

for runtime in vllm llamacpp whisper; do
  [ -d "$kit/$runtime" ] || continue
  for recipe in "$kit/$runtime"/*.yml; do
    [ -e "$recipe" ] || continue
    for variant in $(runtime_variants "$runtime"); do
      render "$runtime/$(basename "$recipe")" "$variant" "$synthetic" synthetic
    done
  done
done

[ "$#" -gt 0 ] || set -- "$kit/hosts/example.env"
for host in "$@"; do
  [ -f "$host" ] || die 2 "no such host file: $host"
  label="$(basename "$host")"
  for fn in CHAT EMBED RERANK ASR; do
    runtime="$(env_get "$host" "SFM_${fn}_RUNTIME")"
    [ -n "$runtime" ] || continue
    variant="$(env_get "$host" "SFM_${fn}_VARIANT")"
    recipe="$runtime/$(printf '%s' "$fn" | tr 'A-Z' 'a-z').yml"
    # A profile no recipe has renders no service, and `config` still succeeds: check it here.
    if ! variants="$(runtime_variants "$runtime")"; then
      echo "FAIL $recipe [$variant] $label: the kit has no runtime $runtime (vllm, llamacpp or whisper)"
      failed=1
    elif [ -z "$variant" ]; then
      echo "FAIL $recipe [] $label: SFM_${fn}_VARIANT is not set"
      failed=1
    else
      case " $variants " in
        *" $variant "*) render "$recipe" "$variant" "$host" "$label" ;;
        *)
          echo "FAIL $recipe [$variant] $label: $variant is not a variant of $runtime ($variants)"
          failed=1
          ;;
      esac
    fi
  done
done
[ "$failed" -eq 0 ] || exit 1
echo "RECIPES OK"
