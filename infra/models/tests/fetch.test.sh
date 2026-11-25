#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
# shellcheck source=infra/models/tests/helpers.sh
. "$(dirname "$0")/helpers.sh"

fetch="$KIT/scripts/fetch.sh"
commit=0123456789abcdef0123456789abcdef01234567
base="https://huggingface.co/Qwen/Tiny-1B/resolve/$commit"

# A public repository with a small config, a 3000-byte model, a GGUF and a nested file.
tiny_repo() {
  hf_stub Qwen/Tiny-1B "$commit"
  mkdir -p "$TMP/hf/files/tokenizer" "$TMP/dest"
  printf '{"model_type":"qwen3"}\n' >"$TMP/hf/files/config.json"
  awk 'BEGIN { for (i = 0; i < 3000; i++) printf "%c", 65 + i % 26 }' >"$TMP/hf/files/model.safetensors"
  awk 'BEGIN { for (i = 0; i < 500; i++) printf "%c", 97 + i % 26 }' >"$TMP/hf/files/tiny-Q8_0.gguf"
  printf 'vocab\n' >"$TMP/hf/files/tokenizer/vocab.txt"
  disk_free 900000000
  # SFM_TEST_SH=dash runs the part that executes on the host with dash, the sh of Ubuntu hosts.
  [ -z "${SFM_TEST_SH:-}" ] || stub sh "exec $SFM_TEST_SH \"\$@\""
}
# hf_listing_only: keeps the stub curl of the test for downloads and serves the API from hf_stub.
hf_listing_only() {
  mv "$STUB_BIN/curl" "$TMP/failing-curl"
  hf_stub Qwen/Tiny-1B "$commit"
  mv "$STUB_BIN/curl" "$TMP/hf-curl"
  stub curl 'case "$*" in *resolve*) exec "$TMP/failing-curl" "$@" ;; *) exec "$TMP/hf-curl" "$@" ;; esac'
}
same() { cmp -s "$TMP/hf/files/$1" "$TMP/dest/$1" || fail "$1 differs from the repository copy"; }
downloads() { calls curl | grep -c "/resolve/" || true; }

test_fetch_downloads_and_verifies_every_file() {
  tiny_repo
  run bash "$fetch" Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 0 "exit code: $ERR $OUT"
  for f in config.json model.safetensors tiny-Q8_0.gguf tokenizer/vocab.txt; do same "$f"; done
  assert_eq "$(find "$TMP/dest" -name '*.part' | wc -l | tr -d ' ')" 0 "no partial file may remain"
  assert_contains "$OUT" "fetch: Qwen/Tiny-1B at commit $commit: 4 files, 3529 bytes, into $TMP/dest"
  assert_contains "$OUT" "fetch: ok model.safetensors"
  assert_contains "$(calls curl | grep model.safetensors)" "$base/model.safetensors"
}

test_fetch_resumes_and_verifies() {
  tiny_repo
  head -c 1000 "$TMP/hf/files/model.safetensors" >"$TMP/dest/model.safetensors.part"
  run bash "$fetch" --include model.safetensors Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 0 "exit code: $ERR $OUT"
  same model.safetensors
  assert_contains "$(calls curl | grep model.safetensors)" "$(printf -- '-C\t-\t-o\t%s/model.safetensors.part' "$TMP/dest")"
  assert_eq "$([ -e "$TMP/dest/model.safetensors.part" ] && echo left || echo gone)" gone
}

test_fetch_rejects_checksum_mismatch() {
  tiny_repo
  printf '[{"type":"file","size":3000,"path":"model.safetensors","lfs":{"oid":"%064d"}}]' 0 >"$TMP/hf/tree.json"
  run bash "$fetch" Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 1 "exit code"
  assert_contains "$OUT" "fetch: checksum mismatch for model.safetensors"
  assert_eq "$(ls "$TMP/dest")" "" "neither the final file nor the partial one may remain"
  assert_eq "$(find "$TMP/dest/.sfm-fetch" -type f | wc -l | tr -d ' ')" 0 "no record of the failed file may remain"
}

test_fetch_refuses_when_disk_is_short() {
  tiny_repo
  disk_free 1000
  run bash "$fetch" Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 5 "exit code"
  assert_contains "$OUT" "fetch: not enough disk space in $TMP/dest"
  assert_eq "$(downloads)" 0 "nothing may be downloaded"
}

test_fetch_never_sends_a_token() {
  tiny_repo
  HF_TOKEN=hf_secret_value HUGGING_FACE_HUB_TOKEN=hf_secret_value run bash "$fetch" Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_not_contains "$(calls curl)" "hf_secret_value"
  assert_not_contains "$(calls curl)" "Authorization"
  assert_not_contains "$(calls curl)" "netrc"
  assert_every_line "$(calls curl)" "$(printf -- '--proto\t=https')"
}

test_fetch_include_selects_files() {
  tiny_repo
  run bash "$fetch" --include '*.gguf' --include 'tokenizer/*' Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_eq "$(cd "$TMP/dest" && find . -type f ! -path './.sfm-fetch/*' | sort | tr '\n' ' ')" "./tiny-Q8_0.gguf ./tokenizer/vocab.txt "
  run bash "$fetch" --include '*.bin' Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 2 "exit code when nothing matches"
}

test_fetch_skips_complete_files() {
  tiny_repo
  run bash "$fetch" Qwen/Tiny-1B "$TMP/dest"
  reset_calls
  run bash "$fetch" Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_eq "$(downloads)" 0 "complete files are not downloaded again"
  assert_contains "$OUT" "fetch: present model.safetensors"
}

test_fetch_dry_run_lists_without_downloading() {
  tiny_repo
  run bash "$fetch" --dry-run --revision v1 Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_contains "$OUT" "fetch: would get model.safetensors (3000 bytes)"
  assert_contains "$(calls curl | head -n 1)" "https://huggingface.co/api/models/Qwen/Tiny-1B/revision/v1"
  assert_eq "$(downloads)" 0
  assert_eq "$(ls -A "$TMP/dest")" ""
}

test_fetch_runs_on_the_host_over_ssh() {
  tiny_repo
  fake_host
  run bash "$fetch" --ssh tester@gpu.example Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 0 "exit code: $ERR $OUT"
  same model.safetensors
  assert_eq "$(calls ssh | wc -l | tr -d ' ')" 2 "one access check, one download session"
  assert_contains "$(calls ssh | sed -n 2p)" "$(printf 'tester@gpu.example\tsh\t-s\t--\t%s\t%s' "$TMP/dest" "$base")"
  assert_every_line "$(calls ssh)" "BatchMode=yes"
  stub ssh 'echo "Permission denied (publickey)." >&2; exit 255'
  run bash "$fetch" --ssh tester@gpu.example Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 4 "exit code without key access"
}

test_fetch_rejects_unsafe_arguments() {
  tiny_repo
  for repo in ../Tiny Qwen 'Qwen/Tiny;id' Qwen/a/b; do
    run bash "$fetch" "$repo" "$TMP/dest"
    assert_eq "$CODE" 2 "exit code for REPO $repo"
  done
  run bash "$fetch" Qwen/Tiny-1B relative/dest
  assert_eq "$CODE" 2 "exit code for a relative DEST"
  run bash "$fetch" Qwen/Tiny-1B '/srv/models;reboot'
  assert_eq "$CODE" 2 "exit code for DEST with shell characters"
  assert_eq "$(calls curl)" "" "no request for invalid arguments"
  printf '[{"type":"file","size":4,"path":"../evil"}]' >"$TMP/hf/tree.json"
  run bash "$fetch" Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 1 "exit code for a file name that climbs out of DEST"
  assert_contains "$ERR" "refusing an unsafe file name in Qwen/Tiny-1B: ../evil"
}

# Hugging Face metadata is data: a commit id, a size or a checksum that is not what it should be
# never reaches a shell, here or on the host (final review, important 1).
test_fetch_refuses_a_commit_that_is_not_a_commit() {
  tiny_repo
  fake_host
  printf '%s\n' '0;touch${IFS}PWNED;#aaaaaaaaaaaaaaaaaaaa' >"$TMP/hf/commit"
  cd "$TMP"
  run bash "$fetch" --ssh tester@gpu.example Qwen/Tiny-1B "$TMP/dest"
  cd - >/dev/null
  assert_eq "$([ -e "$TMP/PWNED" ] && echo ran || echo safe)" safe "the commit id ran as a command on the host"
  assert_eq "$CODE" 1 "exit code: $OUT $ERR"
  assert_contains "$ERR" "unexpected commit id for Qwen/Tiny-1B"
  assert_eq "$(calls ssh)" "" "nothing may reach the host"
}

test_fetch_refuses_a_size_that_is_not_a_number() {
  tiny_repo
  printf '[{"type":"file","oid":"%040d","size":"BASH_VERSINFO[$(touch${IFS}%s/PWNED)]","path":"model.safetensors"}]' 0 "$TMP" >"$TMP/hf/tree.json"
  run bash "$fetch" --dry-run Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$([ -e "$TMP/PWNED" ] && echo ran || echo safe)" safe "the size ran as a command"
  assert_eq "$CODE" 1 "exit code: $OUT $ERR"
  assert_contains "$ERR" "unexpected size for model.safetensors in Qwen/Tiny-1B"
}

test_fetch_refuses_a_checksum_that_is_not_one() {
  tiny_repo
  printf '[{"type":"file","oid":"%040d","size":4,"path":"model.safetensors","lfs":{"oid":"not-a-sha"}}]' 0 >"$TMP/hf/tree.json"
  run bash "$fetch" --dry-run Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 1 "exit code: $OUT $ERR"
  assert_contains "$ERR" "unexpected checksum for model.safetensors in Qwen/Tiny-1B"
}

# A new revision whose files keep their sizes must still replace them (important 2).
test_fetch_replaces_files_that_changed_at_the_same_size() {
  tiny_repo
  run bash "$fetch" Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 0 "first run: $ERR $OUT"
  awk 'BEGIN { for (i = 0; i < 3000; i++) printf "%c", 90 - i % 26 }' >"$TMP/hf/files/model.safetensors"
  printf '{"model_type":"qwen9"}\n' >"$TMP/hf/files/config.json"
  printf '%s\n' fedcba9876543210fedcba9876543210fedcba98 >"$TMP/hf/commit"
  run bash "$fetch" Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 0 "second run: $ERR $OUT"
  same model.safetensors
  same config.json
  assert_contains "$OUT" "fetch: ok model.safetensors"
  assert_contains "$OUT" "fetch: present tiny-Q8_0.gguf"
}

# A file that only lost its stamp, or a partial file left by another revision, is fetched again.
test_fetch_trusts_only_files_it_verified() {
  tiny_repo
  printf 'XXXX' >"$TMP/dest/config.json.part"
  awk 'BEGIN { for (i = 0; i < 3000; i++) printf "Z" }' >"$TMP/dest/model.safetensors"
  run bash "$fetch" Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 0 "exit code: $ERR $OUT"
  same model.safetensors
  same config.json
}

# A failure says whether running again can help (important 3).
test_fetch_says_when_running_again_will_not_help() {
  tiny_repo
  printf '[{"type":"file","oid":"%040d","size":4,"path":"gone.bin"}]' 0 >"$TMP/hf/tree.json"
  run bash "$fetch" Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 1 "exit code: $ERR $OUT"
  assert_contains "$OUT" "fetch: gone.bin: HTTP 404 from $base/gone.bin; running again will not help"
  assert_not_contains "$OUT" "resume"
}

test_fetch_says_when_running_again_resumes() {
  tiny_repo
  stub curl 'case "$*" in *resolve*) printf 000; exit 18 ;; esac; exit 0'
  hf_listing_only
  run bash "$fetch" --include model.safetensors Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 1 "exit code: $ERR $OUT"
  assert_contains "$OUT" "fetch: download of model.safetensors stopped (curl exit 18); run the same command again to resume"
}

# the part that runs on the host, alone: fetch-files.sh with a manifest, under PATH=$1.
host_part() {
  { cat "$KIT/scripts/fetch-files.sh"
    printf "fetch_all <<'SFM_MANIFEST'\n3000\t%s\t%s\tmodel.safetensors\nSFM_MANIFEST\n" "$(sha256 <"$TMP/hf/files/model.safetensors")" "$(sha256 <"$TMP/hf/files/model.safetensors")"
  } | env PATH="$1" sh -s -- "$TMP/dest" "$base"
}
# toolbox DIR TOOL...: DIR holds links to the named tools of this machine and the test stubs.
toolbox() {
  local dir="$1" tool
  shift
  mkdir -p "$dir"
  for tool in "$@"; do
    if [ -x "$STUB_BIN/$tool" ]; then
      ln -sf "$STUB_BIN/$tool" "$dir/$tool"
    elif command -v "$tool" >/dev/null 2>&1; then
      ln -sf "$(command -v "$tool")" "$dir/$tool"
    fi
  done
}

test_fetch_host_part_needs_curl_and_a_checksum_tool() {
  tiny_repo
  toolbox "$TMP/no-curl" bash dash sh cat mkdir df awk wc tr dirname mv rm cut sha256sum shasum
  run host_part "$TMP/no-curl"
  assert_eq "$CODE" 1 "exit code without curl: $ERR $OUT"
  assert_contains "$OUT" "fetch: curl is missing on this machine; install it and run the same command again"
  toolbox "$TMP/no-sha" bash dash sh cat mkdir df awk wc tr dirname mv rm cut curl
  rm -f "$TMP/no-sha/sha256sum" "$TMP/no-sha/shasum"
  run host_part "$TMP/no-sha"
  assert_eq "$CODE" 1 "exit code without a checksum tool: $ERR $OUT"
  assert_contains "$OUT" "fetch: neither sha256sum nor shasum is installed on this machine"
  assert_eq "$(calls curl | grep -c resolve || true)" 0 "nothing may be downloaded that cannot be verified"
}

# The tree listing comes in pages of at most 1000 entries; one page of a longer list is refused
# rather than fetched in part (minor 4).
test_fetch_refuses_a_listing_with_more_pages() {
  tiny_repo
  printf 'HTTP/2 200\r\nlink: <https://huggingface.co/api/models/Qwen/Tiny-1B/tree/%s?recursive=true&cursor=abc>; rel="next"\r\n\r\n' "$commit" >"$TMP/hf/headers"
  run bash "$fetch" --dry-run Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 1 "exit code: $ERR $OUT"
  assert_contains "$ERR" "Qwen/Tiny-1B lists more files than one page holds"
}

test_fetch_curl_never_reads_a_curlrc() {
  tiny_repo
  run bash "$fetch" Qwen/Tiny-1B "$TMP/dest"
  assert_eq "$CODE" 0 "exit code: $ERR"
  assert_every_line "$(calls curl | cut -f2)" "-q"
}

run_tests "$@"
