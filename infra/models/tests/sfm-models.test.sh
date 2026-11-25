#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
# shellcheck source=infra/models/tests/helpers.sh
. "$(dirname "$0")/helpers.sh"

sfm="$KIT/sfm-models"
export SFM_HOSTS_DIR="$TMP/hosts"

# A host that runs chat on vLLM with AMD GPUs; embed is not assigned to it.
amd_host() {
  mkdir -p "$SFM_HOSTS_DIR"
  cat >"$SFM_HOSTS_DIR/gpu-amd.env" <<'EOF'
SFM_SSH_TARGET=tester@gpu.example
SFM_ENDPOINT_HOST=192.0.2.10
SFM_MODELS_DIR=/srv/sfm/models
SFM_VIDEO_GID=44
SFM_RENDER_GID=110
SFM_CHAT_RUNTIME=vllm
SFM_CHAT_VARIANT=amd
SFM_CHAT_PORT=8000
SFM_CHAT_REPO=Qwen/Qwen3.8-27B-FP8
SFM_CHAT_MODEL=Qwen3.8-27B-FP8
SFM_CHAT_NAME=Qwen/Qwen3.8-27B-FP8
SFM_EMBED_RUNTIME=
EOF
  fake_host
  docker_stub
}
compose_calls() { calls docker | grep "	compose	-p	" || true; }

test_up_starts_the_function_on_the_host() {
  amd_host
  run bash "$sfm" up chat gpu-amd
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_eq "$(compose_calls)" "$(printf 'docker\tcompose\t-p\tsfm-chat\t-f\t%s/vllm/chat.yml\t--env-file\t%s/gpu-amd.env\t--profile\tamd\tup\t-d\t--remove-orphans' "$KIT" "$SFM_HOSTS_DIR")"
  assert_eq "$(sort -u "$TMP/docker_host.log" | grep ssh)" "ssh://tester@gpu.example"
  assert_contains "$OUT" "sfm-chat is starting on gpu-amd: http://192.0.2.10:8000/v1 (model Qwen/Qwen3.8-27B-FP8)"
  assert_contains "$(calls ssh | sed -n 2p)" "$(printf 'tester@gpu.example\tsh\t-s\t--\t/srv/sfm/models\t8000')"
}

test_up_refuses_port_in_use() {
  amd_host
  listen 8000
  printf 'vllm-test|vllm/vllm-openai-xpu:v0.30.0|0.0.0.0:8000->8000/tcp|bridge|\n' >"$TMP/docker_ps"
  run bash "$sfm" up chat gpu-amd
  assert_eq "$CODE" 3 "exit code"
  assert_contains "$ERR" "port 8000 on gpu-amd is already in use: container vllm-test (vllm/vllm-openai-xpu:v0.30.0)"
  assert_contains "$ERR" "Choose a free port with SFM_CHAT_PORT in $SFM_HOSTS_DIR/gpu-amd.env"
  assert_eq "$(compose_calls)" "" "nothing may be started"
}

test_up_refuses_port_held_by_a_process() {
  amd_host
  listen 8000
  run bash "$sfm" up chat gpu-amd
  assert_eq "$CODE" 3 "exit code"
  assert_contains "$ERR" "unknown; not a container that publishes it"
  assert_eq "$(compose_calls)" ""
}

test_up_allows_port_held_by_own_project() {
  amd_host
  listen 8000
  printf 'sfm-chat|vllm/vllm-openai-rocm:v0.34.0|0.0.0.0:8000->8000/tcp|sfm-chat_default|sfm-chat\n' >"$TMP/docker_ps"
  run bash "$sfm" up chat gpu-amd
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_contains "$(compose_calls)" "up	-d	--remove-orphans"
}

test_up_stops_without_key_access() {
  amd_host
  stub ssh 'echo "tester@gpu.example: Permission denied (publickey)." >&2; exit 255'
  run bash "$sfm" up chat gpu-amd
  assert_eq "$CODE" 4 "exit code"
  assert_contains "$ERR" "this kit never uses passwords"
  assert_eq "$(calls docker)" "" "no docker call without key access"
}

test_every_ssh_call_is_batch_mode() {
  amd_host
  run bash "$sfm" up chat gpu-amd
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_eq "$(calls ssh | wc -l | tr -d ' ')" 3 "access check, port check and docker's own connection"
  assert_contains "$(calls ssh | sed -n 3p)" "$(printf 'docker\tsystem\tdial-stdio')"
  assert_every_line "$(calls ssh)" "BatchMode=yes"
  assert_every_line "$(calls ssh)" "PasswordAuthentication=no"
}

test_up_names_missing_variable() {
  amd_host
  grep -v '^SFM_CHAT_MODEL=' "$SFM_HOSTS_DIR/gpu-amd.env" >"$TMP/h" && mv "$TMP/h" "$SFM_HOSTS_DIR/gpu-amd.env"
  run bash "$sfm" up chat gpu-amd
  assert_eq "$CODE" 2 "exit code"
  assert_eq "$ERR" "sfm: $SFM_HOSTS_DIR/gpu-amd.env: SFM_CHAT_MODEL is not set"
  assert_eq "$(calls ssh)" "" "no remote call for a broken host file"
}

test_unassigned_function_is_refused() {
  amd_host
  run bash "$sfm" up embed gpu-amd
  assert_eq "$CODE" 2 "exit code"
  assert_contains "$ERR" "does not assign embed to this host (SFM_EMBED_RUNTIME is empty)"
  assert_eq "$(calls ssh)" ""
}

test_gpu_groups_must_be_numeric() {
  amd_host
  sed 's/^SFM_RENDER_GID=110$/SFM_RENDER_GID=render/' "$SFM_HOSTS_DIR/gpu-amd.env" >"$TMP/h" && mv "$TMP/h" "$SFM_HOSTS_DIR/gpu-amd.env"
  run bash "$sfm" up chat gpu-amd
  assert_eq "$CODE" 2 "exit code"
  assert_contains "$ERR" "SFM_RENDER_GID must be the numeric group id from the inventory"
}

test_rejects_bad_arguments() {
  amd_host
  run bash "$sfm" up chats gpu-amd
  assert_eq "$CODE" 2 "unknown function"
  run bash "$sfm" up chat ../gpu-amd
  assert_eq "$CODE" 2 "alias with a path"
  run bash "$sfm" restart chat gpu-amd
  assert_eq "$CODE" 2 "unknown command"
  assert_contains "$ERR" "usage: sfm-models"
  run bash "$sfm" up chat gpu-nowhere
  assert_eq "$CODE" 2 "missing host file"
  assert_eq "$(calls ssh)" ""
}

test_down_stops_only_the_function_project() {
  amd_host
  run bash "$sfm" down chat gpu-amd
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_eq "$(compose_calls)" "$(printf 'docker\tcompose\t-p\tsfm-chat\tdown')"
}

test_logs_passes_tail_and_follow() {
  amd_host
  run bash "$sfm" logs chat gpu-amd --tail 50 --follow
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_eq "$(compose_calls)" "$(printf 'docker\tcompose\t-p\tsfm-chat\tlogs\t--tail\t50\t--follow')"
}

test_status_reports_container_and_endpoint() {
  amd_host
  printf 'sfm-chat  Up 3 minutes (healthy)\n' >"$TMP/compose_ps"
  stub curl 'echo "{\"data\":[{\"id\":\"Qwen/Qwen3.8-27B-FP8\"}]}"'
  run bash "$sfm" status chat gpu-amd
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_contains "$OUT" "sfm-chat  Up 3 minutes (healthy)"
  assert_contains "$OUT" "http://192.0.2.10:8000/v1 answers; models: Qwen/Qwen3.8-27B-FP8"
  assert_contains "$(calls curl)" "http://192.0.2.10:8000/v1/models"
}

test_status_of_a_whisper_server_uses_its_health_route() {
  amd_host
  printf '%s\n' SFM_ASR_RUNTIME=whisper SFM_ASR_VARIANT=vulkan SFM_ASR_PORT=8013 >>"$SFM_HOSTS_DIR/gpu-amd.env"
  stub curl 'echo "{\"status\":\"ok\"}"'
  run bash "$sfm" status asr gpu-amd
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_eq "$(calls curl | awk -F'\t' '{ print $NF }')" "http://192.0.2.10:8013/health"
  assert_contains "$OUT" "sfm: http://192.0.2.10:8013/health answers (whisper.cpp server; it has no /v1/models)"
}

test_status_fails_when_endpoint_is_silent() {
  amd_host
  stub curl 'exit 7'
  run bash "$sfm" status chat gpu-amd
  assert_eq "$CODE" 1 "exit code"
  assert_contains "$ERR" "http://192.0.2.10:8000/v1 does not answer yet"
}

pull_host() { # the AMD host, its models directory on this machine, and a GGUF-only include
  amd_host
  sed "s|^SFM_MODELS_DIR=.*|SFM_MODELS_DIR=$TMP/models|" "$SFM_HOSTS_DIR/gpu-amd.env" >"$TMP/h"
  printf '%s\n' 'SFM_CHAT_REVISION=main' 'SFM_CHAT_INCLUDE=*.gguf mmproj-*' >>"$TMP/h"
  mv "$TMP/h" "$SFM_HOSTS_DIR/gpu-amd.env"
  hf_stub Qwen/Qwen3.8-27B-FP8 0123456789abcdef0123456789abcdef01234567
  printf 'weights' >"$TMP/hf/files/model-Q6_K.gguf"
  printf 'projector' >"$TMP/hf/files/mmproj-F16.gguf"
  printf '{}' >"$TMP/hf/files/config.json"
  disk_free 900000000
}

test_pull_fetches_image_and_model_on_the_host() {
  pull_host
  run bash "$sfm" pull chat gpu-amd
  assert_eq "$CODE" 0 "exit code: $ERR $OUT"
  assert_contains "$(compose_calls)" "$(printf -- '--profile\tamd\tpull')"
  assert_eq "$(cd "$TMP/models/Qwen3.8-27B-FP8" && ls | tr '\n' ' ')" "mmproj-F16.gguf model-Q6_K.gguf "
  assert_contains "$(calls ssh)" "$(printf 'sh\t-s\t--\t%s/models/Qwen3.8-27B-FP8' "$TMP")"
  assert_every_line "$(calls ssh)" "BatchMode=yes"
}

test_pull_dry_run_downloads_nothing() {
  pull_host
  run bash "$sfm" pull chat gpu-amd --dry-run
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_contains "$OUT" "fetch: would get model-Q6_K.gguf (7 bytes)"
  assert_eq "$(compose_calls)" "" "no image pull on a dry run"
  assert_eq "$([ -d "$TMP/models" ] && echo made || echo absent)" absent
}

# disk_split DOCKER_KIB MODELS_KIB: a df that reports DOCKER_KIB free for Docker's directory and
# MODELS_KIB everywhere else.
disk_split() {
  mkdir -p "$TMP/root/var/lib/docker"
  stub df "case \"\$*\" in *docker*) kib=$1 ;; *) kib=$2 ;; esac
printf 'Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/sda1 999999999 1 %s 1%% /\n' \"\$kib\""
}

# The image lands on the disk the owner's containers run from: pull refuses before it fills it
# (final review, important 5).
test_pull_refuses_when_docker_has_no_room_for_the_image() {
  pull_host
  disk_split 10485760 900000000
  run bash "$sfm" pull chat gpu-amd
  assert_eq "$CODE" 5 "exit code: $ERR $OUT"
  assert_contains "$ERR" "Docker's directory on gpu-amd has 10 GiB free; a vllm image needs at least 40 GiB"
  assert_contains "$ERR" "SFM_DOCKER_MIN_FREE_GIB"
  assert_eq "$(compose_calls)" "" "no image may be pulled"
  assert_eq "$([ -d "$TMP/models" ] && echo made || echo absent)" absent "no model file before there is room for the image"
  printf 'SFM_DOCKER_MIN_FREE_GIB=8\n' >>"$SFM_HOSTS_DIR/gpu-amd.env"
  run bash "$sfm" pull chat gpu-amd
  assert_eq "$CODE" 0 "with a lower minimum: $ERR $OUT"
  assert_contains "$(compose_calls)" "$(printf -- '--profile\tamd\tpull')"
}

# When the model files share Docker's disk, the room is measured again after they land.
test_pull_measures_docker_again_after_the_model_files() {
  pull_host
  mkdir -p "$TMP/root/var/lib/docker"
  stub df 'kib=900000000
case "$*" in *docker*) [ -z "$(ls "$TMP/models" 2>/dev/null)" ] || kib=1048576 ;; esac
printf "Filesystem 1024-blocks Used Available Capacity Mounted on\n/dev/sda1 999999999 1 %s 1%% /\n" "$kib"'
  run bash "$sfm" pull chat gpu-amd
  assert_eq "$CODE" 5 "exit code: $ERR $OUT"
  assert_contains "$OUT" "fetch: done"
  assert_contains "$ERR" "Docker's directory on gpu-amd has 1 GiB free"
  assert_eq "$(compose_calls)" "" "no image may be pulled"
}

# Compose prefers an exported variable to --env-file: none may reach it (minor 1).
test_exported_sfm_variables_never_reach_compose() {
  amd_host
  SFM_CHAT_PORT=9999 SFM_MODELS_DIR=/elsewhere run bash "$sfm" up chat gpu-amd
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_eq "$(tr -d ' \n' <"$TMP/docker_env.log")" "" "SFM_ variables reached docker: $(sort -u "$TMP/docker_env.log")"
}

# whisper.cpp's server takes the URL without /v1 (minor 5).
test_up_of_a_whisper_server_prints_its_bare_url() {
  amd_host
  printf '%s\n' SFM_ASR_RUNTIME=whisper SFM_ASR_VARIANT=vulkan SFM_ASR_PORT=8013 SFM_ASR_MODEL=ggml-large-v3-turbo.bin \
    SFM_ASR_NAME=whisper-1 >>"$SFM_HOSTS_DIR/gpu-amd.env"
  run bash "$sfm" up asr gpu-amd
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_contains "$OUT" "sfm-asr is starting on gpu-amd: http://192.0.2.10:8013 (model whisper-1)"
}

# An SSH target that starts with - would be an option of ssh, such as -oProxyCommand (minor 13).
test_an_ssh_target_must_not_be_an_option() {
  amd_host
  sed 's/^SFM_SSH_TARGET=.*/SFM_SSH_TARGET=-oProxyCommand=true/' "$SFM_HOSTS_DIR/gpu-amd.env" >"$TMP/h"
  mv "$TMP/h" "$SFM_HOSTS_DIR/gpu-amd.env"
  for cmd in up down status logs pull; do
    run bash "$sfm" "$cmd" chat gpu-amd
    assert_eq "$CODE" 2 "$cmd: exit code"
    assert_contains "$ERR" "SFM_SSH_TARGET must be user@host, not an option"
  done
  assert_eq "$(calls ssh)" "" "ssh may not run"
}

run_tests "$@"
