#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
# shellcheck source=infra/models/tests/helpers.sh
. "$(dirname "$0")/helpers.sh"
# These tests run the real `docker compose config`, which never contacts a daemon.

host_file() { # writes $TMP/host.env from the arguments, one KEY=VALUE each
  printf '%s\n' "$@" >"$TMP/host.env"
}
reference_host() {
  host_file SFM_MODELS_DIR=/srv/sfm/models SFM_VIDEO_GID=44 SFM_RENDER_GID=110 \
    SFM_CHAT_MODEL=Qwen3.8-27B-FP8 SFM_CHAT_NAME=Qwen/Qwen3.8-27B-FP8 SFM_CHAT_GPUS=0,1 \
    SFM_CHAT_TP=2 SFM_CHAT_CTX=65536 \
    SFM_EMBED_MODEL=Qwen3-Embedding-8B SFM_EMBED_NAME=Qwen/Qwen3-Embedding-8B \
    SFM_RERANK_MODEL=Qwen3-Reranker-8B SFM_RERANK_NAME=Qwen/Qwen3-Reranker-8B SFM_RERANK_GPUS=2 \
    'SFM_RERANK_HF_OVERRIDES={"architectures":["Qwen3ForSequenceClassification"],"classifier_from_token":["no","yes"],"is_original_qwen3_reranker":true}' \
    SFM_RERANK_CHAT_TEMPLATE=/etc/sfm/qwen3_reranker.jinja \
    SFM_ASR_MODEL=Qwen3-ASR-1.7B SFM_ASR_NAME=Qwen/Qwen3-ASR-1.7B
}
# render RECIPE PROFILE: the rendered project as JSON in OUT (exit code in CODE).
render() { run docker compose -f "$KIT/$1" --env-file "$TMP/host.env" --profile "$2" config --format json; }
q() { printf '%s' "$OUT" | jq -c "$1"; }

test_vllm_chat_amd_renders_the_reference_command() {
  reference_host
  render vllm/chat.yml amd
  assert_eq "$CODE" 0 "render exit code: $ERR"
  assert_eq "$(q .services.amd.command)" '["/models/Qwen3.8-27B-FP8","--served-model-name","Qwen/Qwen3.8-27B-FP8","--host","0.0.0.0","--port","8000","--tensor-parallel-size","2","--gpu-memory-utilization","0.90","--max-model-len","65536","--reasoning-parser","qwen3","--limit-mm-per-prompt","{\"image\": 8, \"video\": 0}","--mm-encoder-tp-mode","data"]'
  assert_eq "$(q .services.amd.entrypoint)" '["vllm","serve"]'
  assert_eq "$(q .services.amd.image)" '"vllm/vllm-openai-rocm:v0.34.0"'
  assert_eq "$(q .services.amd.container_name)" '"sfm-chat"'
  assert_eq "$(q .name)" '"sfm-chat"'
}

test_vllm_variants_select_gpus_per_vendor() {
  reference_host
  render vllm/chat.yml nvidia
  assert_eq "$(q .services.nvidia.gpus)" '[{"count":-1}]'
  assert_eq "$(q .services.nvidia.environment.CUDA_VISIBLE_DEVICES)" '"0,1"'
  assert_eq "$(q .services.nvidia.image)" '"vllm/vllm-openai:v0.34.0"'
  render vllm/chat.yml amd
  assert_eq "$(q '[.services.amd.devices[].source]')" '["/dev/kfd","/dev/dri"]'
  assert_eq "$(q .services.amd.group_add)" '["44","110"]'
  assert_eq "$(q .services.amd.environment.HIP_VISIBLE_DEVICES)" '"0,1"'
  assert_eq "$(q .services.amd.security_opt)" '["seccomp=unconfined"]'
  render vllm/chat.yml intel
  assert_eq "$(q .services.intel.privileged)" true
  assert_eq "$(q .services.intel.entrypoint)" null "the Intel images keep their own entrypoint"
  assert_eq "$(q .services.intel.environment.ZE_AFFINITY_MASK)" '"0,1"'
  assert_contains "$(q '[.services.intel.volumes[].source]')" '"/dev/dri/by-path"'
}

test_models_are_mounted_read_only_and_offline() {
  reference_host
  for recipe in vllm/chat.yml vllm/embed.yml vllm/rerank.yml vllm/asr.yml; do
    render "$recipe" amd
    assert_eq "$(q '.services.amd.volumes[0] | [.source, .target, .read_only]')" '["/srv/sfm/models","/models",true]' "$recipe"
    assert_eq "$(q '.services.amd.environment | [.HF_HUB_OFFLINE, .VLLM_NO_USAGE_STATS, .DO_NOT_TRACK]')" '["1","1","1"]' "$recipe"
  done
  render vllm/embed.yml amd
  assert_eq "$(q '.services.amd.ports[0] | [.host_ip, .published, .target]')" '["0.0.0.0","8001",8000]'
}

test_compose_requires_model_and_models_dir() {
  host_file SFM_CHAT_MODEL=m SFM_CHAT_NAME=n
  render vllm/chat.yml nvidia
  assert_eq "$CODE" 1 "exit code without SFM_MODELS_DIR"
  assert_contains "$ERR" "set SFM_MODELS_DIR in the host file"
  host_file SFM_MODELS_DIR=/srv/sfm/models SFM_EMBED_NAME=n
  render vllm/embed.yml intel
  assert_eq "$CODE" 1 "exit code without SFM_EMBED_MODEL"
  assert_contains "$ERR" "set SFM_EMBED_MODEL in the host file"
}

test_vllm_embed_runs_as_pooling_model() {
  reference_host
  render vllm/embed.yml nvidia
  assert_contains "$(q .services.nvidia.command)" '"--runner","pooling","--convert","embed"'
  assert_eq "$(q .name)" '"sfm-embed"'
}

test_vllm_rerank_keeps_the_overrides_as_one_argument() {
  reference_host
  render vllm/rerank.yml amd
  assert_contains "$(q .services.amd.command)" '"--runner","pooling","--hf-overrides","{\"architectures\":[\"Qwen3ForSequenceClassification\"],\"classifier_from_token\":[\"no\",\"yes\"],\"is_original_qwen3_reranker\":true}","--chat-template","/etc/sfm/qwen3_reranker.jinja"'
  assert_eq "$(q .services.amd.environment.HIP_VISIBLE_DEVICES)" '"2"'
  assert_eq "$(q '.services.amd.configs[0].target')" '"/etc/sfm/qwen3_reranker.jinja"'
  # The injected template must be byte-identical to vLLM's qwen3_reranker.jinja.
  assert_eq "$(printf '%s' "$OUT" | jq -j .configs.qwen3_reranker.content | sha256)" \
    e1ee98e69aab7b2da366edf1c50efcef37e34b4a0c50fb816336213e68d9047a
}

test_optional_flags_appear_only_when_set() {
  reference_host
  render vllm/rerank.yml nvidia
  assert_not_contains "$(q .services.nvidia.command)" '--quantization'
  echo SFM_RERANK_QUANTIZATION=fp8 >>"$TMP/host.env"
  echo 'SFM_RERANK_EXTRA_ARGS=--enforce-eager --max-num-seqs 8' >>"$TMP/host.env"
  render vllm/rerank.yml nvidia
  assert_contains "$(q .services.nvidia.command)" '"--quantization","fp8","--enforce-eager","--max-num-seqs","8"'
  host_file SFM_MODELS_DIR=/srv/sfm/models SFM_RERANK_MODEL=m SFM_RERANK_NAME=n
  render vllm/rerank.yml nvidia
  assert_not_contains "$(q .services.nvidia.command)" '--hf-overrides' "no overrides unless the host file sets them"
}

test_every_recipe_renders_for_every_variant() {
  run bash "$KIT/scripts/validate-recipes.sh"
  assert_eq "$CODE" 0 "validate-recipes exit code: $OUT"
  assert_eq "$(printf '%s\n' "$OUT" | tail -n 1)" "RECIPES OK"
  assert_eq "$(printf '%s\n' "$OUT" | grep -c '^ok   vllm/.* synthetic$')" 12 "4 vLLM recipes x 3 variants"
  assert_contains "$OUT" "ok   vllm/chat.yml [amd] example.env"
  assert_contains "$OUT" "ok   vllm/rerank.yml [amd] example.env"
}

test_validate_recipes_reports_a_broken_host_file() {
  host_file SFM_MODELS_DIR=/srv/sfm/models SFM_CHAT_RUNTIME=vllm SFM_CHAT_VARIANT=amd SFM_CHAT_NAME=n
  run bash "$KIT/scripts/validate-recipes.sh" "$TMP/host.env"
  assert_eq "$CODE" 1 "exit code"
  assert_contains "$OUT" "FAIL vllm/chat.yml [amd] host.env"
  assert_contains "$OUT" "SFM_CHAT_MODEL"
}

test_llamacpp_chat_rocm_splits_over_two_gpus() {
  reference_host
  printf '%s\n' SFM_CHAT_MODEL=Qwen3.8-27B-GGUF/Qwen3.8-27B-UD-Q6_K.gguf \
    SFM_CHAT_MMPROJ=Qwen3.8-27B-GGUF/mmproj-F16.gguf SFM_CHAT_SPLIT=1,1 >>"$TMP/host.env"
  render llamacpp/chat.yml rocm
  assert_eq "$CODE" 0 "render exit code: $ERR"
  assert_eq "$(q .services.rocm.command)" '["--model","/models/Qwen3.8-27B-GGUF/Qwen3.8-27B-UD-Q6_K.gguf","--mmproj","/models/Qwen3.8-27B-GGUF/mmproj-F16.gguf","--alias","Qwen/Qwen3.8-27B-FP8","--ctx-size","65536","--n-gpu-layers","all","--split-mode","layer","--tensor-split","1,1","--jinja","--reasoning-format","deepseek","--no-webui"]'
  assert_eq "$(q .services.rocm.image)" '"ghcr.io/ggml-org/llama.cpp:server-rocm-b12627"'
  assert_eq "$(q .services.rocm.environment.HIP_VISIBLE_DEVICES)" '"0,1"'
  assert_eq "$(q '.services.rocm.ports[0] | [.published, .target]')" '["8000",8080]'
  render llamacpp/chat.yml vulkan
  assert_eq "$(q .services.vulkan.environment.GGML_VK_VISIBLE_DEVICES)" '"0,1"'
  assert_eq "$(q '[.services.vulkan.devices[].source]')" '["/dev/dri"]'
}

test_llamacpp_embed_and_rerank_flags() {
  reference_host
  render llamacpp/embed.yml cuda
  assert_contains "$(q .services.cuda.command)" '"--embedding","--pooling","last","--ctx-size","8192","--batch-size","8192","--ubatch-size","8192"'
  assert_eq "$(q .services.cuda.image)" '"ghcr.io/ggml-org/llama.cpp:server-cuda-b12627"'
  render llamacpp/rerank.yml rocm
  assert_contains "$(q .services.rocm.command)" '"--rerank","--pooling","rank"'
  assert_eq "$(q .services.rocm.environment.HIP_VISIBLE_DEVICES)" '"2"'
}

test_llamacpp_asr_needs_the_projector() {
  reference_host
  render llamacpp/asr.yml vulkan
  assert_eq "$CODE" 1 "exit code without SFM_ASR_MMPROJ"
  assert_contains "$ERR" "set SFM_ASR_MMPROJ in the host file"
  echo SFM_ASR_MMPROJ=Qwen3-ASR-1.7B-GGUF/mmproj-Qwen3-ASR-1.7B-Q8_0.gguf >>"$TMP/host.env"
  render llamacpp/asr.yml vulkan
  assert_contains "$(q .services.vulkan.command)" '"--mmproj","/models/Qwen3-ASR-1.7B-GGUF/mmproj-Qwen3-ASR-1.7B-Q8_0.gguf"'
}

test_whisper_serves_the_openai_transcription_path() {
  reference_host
  echo SFM_ASR_MODEL=whisper/ggml-large-v3-turbo.bin >>"$TMP/host.env"
  render whisper/asr.yml cpu
  assert_eq "$(q .services.cpu.entrypoint)" '["whisper-server"]'
  assert_eq "$(q .services.cpu.command)" '["--host","0.0.0.0","--port","8080","--model","/models/whisper/ggml-large-v3-turbo.bin","--inference-path","/v1/audio/transcriptions","--convert","--language","auto"]'
  assert_eq "$(q '.services.cpu.ports[0] | [.published, .target]')" '["8003",8080]'
  assert_eq "$(q .services.cpu.healthcheck.test)" '["CMD","curl","-fsS","-o","/dev/null","http://127.0.0.1:8080/health"]'
  render whisper/asr.yml cuda
  assert_eq "$(q .services.cuda.image)" '"ghcr.io/ggml-org/whisper.cpp:main-cuda-5eaee0cc9024eb9e9a99469199920c8b7f5cb9ec"'
}

test_llamacpp_and_whisper_recipes_render_for_every_variant() {
  run bash "$KIT/scripts/validate-recipes.sh"
  assert_eq "$CODE" 0 "validate-recipes exit code: $OUT"
  assert_eq "$(printf '%s\n' "$OUT" | grep -c '^ok   llamacpp/.* synthetic$')" 12 "4 llama.cpp recipes x 3 variants"
  assert_eq "$(printf '%s\n' "$OUT" | grep -c '^ok   whisper/asr.yml .* synthetic$')" 3 "cpu, cuda, vulkan"
}

# An unknown variant selects no service, and `docker compose config` still succeeds (minor 2).
test_validate_recipes_refuses_a_variant_the_runtime_lacks() {
  host_file SFM_MODELS_DIR=/srv/sfm/models SFM_CHAT_RUNTIME=vllm SFM_CHAT_VARIANT=rocm SFM_CHAT_MODEL=m SFM_CHAT_NAME=n \
    SFM_RERANK_RUNTIME=vllm SFM_RERANK_VARIANT= SFM_EMBED_RUNTIME=ollama SFM_EMBED_VARIANT=cpu
  run bash "$KIT/scripts/validate-recipes.sh" "$TMP/host.env"
  assert_eq "$CODE" 1 "exit code: $OUT"
  assert_contains "$OUT" "FAIL vllm/chat.yml [rocm] host.env: rocm is not a variant of vllm (nvidia amd intel)"
  assert_contains "$OUT" "FAIL vllm/rerank.yml [] host.env: SFM_RERANK_VARIANT is not set"
  assert_contains "$OUT" "FAIL ollama/embed.yml [cpu] host.env: the kit has no runtime ollama (vllm, llamacpp or whisper)"
}

# Compose prefers an exported variable to --env-file: none may reach it (minor 1).
test_validate_recipes_hides_exported_sfm_variables() {
  docker_stub
  SFM_CHAT_PORT=9999 run bash "$KIT/scripts/validate-recipes.sh"
  assert_eq "$CODE" 0 "exit code: $OUT $ERR"
  assert_eq "$(tr -d ' \n' <"$TMP/docker_env.log")" "" "SFM_ variables reached docker: $(sort -u "$TMP/docker_env.log")"
}

run_tests "$@"
