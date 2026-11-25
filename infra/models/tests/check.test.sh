#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
# shellcheck source=infra/models/tests/helpers.sh
. "$(dirname "$0")/helpers.sh"

check="$KIT/scripts/check.sh"
base=http://192.0.2.10:8000/v1

# api_stub: a curl that answers every route with $TMP/api/<route>.json (models, chat,
# embeddings, rerank, transcriptions), keeps the JSON request in $TMP/request.json and the
# config it read on stdin (-K -) in $TMP/curl-stdin, and prints -w with $STUB_HTTP (200) and
# $STUB_SECONDS (2.000000).
api_stub() {
  mkdir -p "$TMP/api"
  printf '{"data":[{"id":"model-a"},{"id":"model-b"}]}' >"$TMP/api/models.json"
  stub curl '
out="" fmt="" url="" body=""
while [ "$#" -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift 2 ;;
    -w) fmt="$2"; shift 2 ;;
    -K) [ "$2" = - ] && cat >>"$TMP/curl-stdin"; shift 2 ;;
    --data-binary) body="${2#@}"; shift 2 ;;
    --max-time | -H | -F | --form-string) shift 2 ;;
    -*) shift ;;
    *) url="$1"; shift ;;
  esac
done
[ -z "$body" ] || cp "$body" "$TMP/request.json"
case "$url" in
  */models) name=models ;;
  */chat/completions) name=chat ;;
  */embeddings) name=embeddings ;;
  */rerank) name=rerank ;;
  */audio/transcriptions) name=transcriptions ;;
  *) name=none ;;
esac
cp "$TMP/api/$name.json" "$out" 2>/dev/null || : >"$out"
printf "%s" "$fmt" | sed -e "s/%{http_code}/${STUB_HTTP:-200}/" -e "s/%{time_total}/${STUB_SECONDS:-2.000000}/"'
}
chat_reply() { # CONTENT [COMPLETION_TOKENS]
  jq -n --arg c "$1" --argjson t "${2:-80}" '{choices: [{message: {role: "assistant", content: $c}}], usage: {completion_tokens: $t}}' >"$TMP/api/chat.json"
}
request() { jq -c "$1" "$TMP/request.json"; }

test_chat_passes_with_schema_reply() {
  api_stub
  chat_reply '{"city":"Paris","population_millions":2.1}'
  run bash "$check" chat --url "$base" --model Qwen/Qwen3.8-27B-FP8
  assert_eq "$CODE" 0 "exit code: $OUT $ERR"
  assert_eq "$OUT" 'PASS chat: JSON schema reply {"city":"Paris","population_millions":2.1} in 2.00 s, 40.0 tokens/s'
  assert_eq "$(request .response_format.type)" '"json_schema"'
  assert_eq "$(request .response_format.json_schema.schema.required)" '["city","population_millions"]'
  assert_eq "$(request .model)" '"Qwen/Qwen3.8-27B-FP8"'
  assert_contains "$(calls curl)" "$base/chat/completions"
}

test_chat_fails_when_reasoning_leaks_into_content() {
  api_stub
  chat_reply '<think>France, capital...</think>{"city":"Paris","population_millions":2.1}'
  run bash "$check" chat --url "$base" --model m
  assert_eq "$CODE" 1 "exit code"
  assert_eq "$OUT" "FAIL chat: reasoning leaked into the reply content; serve the model with a reasoning parser"
}

test_chat_fails_on_reply_that_is_not_json() {
  api_stub
  chat_reply 'The capital of France is Paris, about 2.1 million people.'
  run bash "$check" chat --url "$base" --model m
  assert_eq "$CODE" 1 "exit code"
  assert_contains "$OUT" "FAIL chat: the reply is not a JSON object"
  chat_reply '{"city":"Lyon","population_millions":0.5}'
  run bash "$check" chat --url "$base" --model m
  assert_eq "$OUT" "FAIL chat: city is 'lyon', expected Paris"
}

test_chat_enforces_min_tps() {
  api_stub
  chat_reply '{"city":"Paris","population_millions":2.1}' 80
  run bash "$check" chat --url "$base" --model m --min-tps 50
  assert_eq "$CODE" 1 "exit code"
  assert_eq "$OUT" "FAIL chat: 40.0 tokens/s is below 50 (the reply itself was valid)"
}

test_extra_body_is_merged_into_the_request() {
  api_stub
  chat_reply '{"city":"Paris","population_millions":2.1}'
  run bash "$check" chat --url "$base" --model m --extra-body '{"chat_template_kwargs":{"enable_thinking":false}}'
  assert_eq "$CODE" 0 "exit code: $OUT $ERR"
  assert_eq "$(request .chat_template_kwargs)" '{"enable_thinking":false}'
  run bash "$check" chat --url "$base" --model m --extra-body '[1]'
  assert_eq "$CODE" 2 "exit code for a body that is not an object"
}

test_model_defaults_to_first_listed() {
  api_stub
  chat_reply '{"city":"Paris","population_millions":2.1}'
  run bash "$check" chat --url "$base/"
  assert_eq "$CODE" 0 "exit code: $OUT $ERR"
  assert_contains "$(calls curl | head -n 1)" "$base/models"
  assert_eq "$(request .model)" '"model-a"'
}

test_key_is_never_in_argv_or_output() {
  api_stub
  chat_reply '{"city":"Paris","population_millions":2.1}'
  MY_KEY=sk-test-123 run bash "$check" chat --url https://api.example.com/v1 --key-env MY_KEY
  assert_eq "$CODE" 0 "exit code: $OUT $ERR"
  assert_not_contains "$(calls curl)" "sk-test-123"
  assert_not_contains "$OUT$ERR" "sk-test-123"
  assert_contains "$(cat "$TMP/curl-stdin")" 'header = "Authorization: Bearer sk-test-123"'
  EMPTY_KEY="" run bash "$check" chat --url "$base" --key-env EMPTY_KEY
  assert_eq "$CODE" 2 "exit code when the variable is empty"
}

test_http_error_is_a_failure() {
  api_stub
  printf '{"error":"unauthorized"}' >"$TMP/api/chat.json"
  STUB_HTTP=401 run bash "$check" chat --url "$base" --model m
  assert_eq "$CODE" 1 "exit code"
  assert_eq "$OUT" "FAIL chat: HTTP 401 from $base/chat/completions: {\"error\":\"unauthorized\"}"
}

test_vision_reads_the_given_image() {
  api_stub
  run python3 "$KIT/scripts/make-test-image.py" 4817 "$TMP/n.png"; assert_eq "$CODE" 0 "make-test-image exit code: $ERR"
  chat_reply '4817'
  run bash "$check" vision --url "$base" --model m --image "$TMP/n.png" --expect 4817
  assert_eq "$CODE" 0 "exit code: $OUT $ERR"
  assert_eq "$OUT" "PASS vision: read 4817 from the test image in 2.00 s"
  assert_eq "$(request '.messages[0].content[1].image_url.url')" "\"data:image/png;base64,$(base64 <"$TMP/n.png" | tr -d '\n')\""
}

test_vision_draws_a_number_and_fails_on_a_wrong_answer() {
  api_stub
  chat_reply '0000'
  run bash "$check" vision --url "$base" --model m
  assert_eq "$CODE" 1 "exit code"
  case "$OUT" in "FAIL vision: expected "[1-9][0-9][0-9][0-9]", the model answered: 0000") ;; *) fail "unexpected: $OUT" ;; esac
  assert_contains "$(request '.messages[0].content[1].image_url.url')" "data:image/png;base64,iVBORw0KGgo"
}

test_make_test_image_writes_a_png() {
  run python3 "$KIT/scripts/make-test-image.py" 4817 "$TMP/n.png"
  assert_eq "$CODE" 0 "exit code"
  assert_eq "$(head -c 8 "$TMP/n.png" | od -An -tx1 | tr -d ' \n')" 89504e470d0a1a0a
  assert_eq "$(dd if="$TMP/n.png" bs=1 skip=16 count=8 2>/dev/null | od -An -tx1 | tr -d ' \n')" 00000174000000b4 "372 x 180 pixels"
  run python3 "$KIT/scripts/make-test-image.py" 48a7 "$TMP/x.png"
  assert_eq "$CODE" 2 "exit code for something that is not digits"
}

test_usage_errors() {
  api_stub
  run bash "$check" chat
  assert_eq "$CODE" 2 "missing --url"
  run bash "$check" translate --url "$base"
  assert_eq "$CODE" 2 "unknown function"
  assert_contains "$ERR" "usage: check.sh"
  run bash "$check" asr --url "$base" --expect "hello"
  assert_eq "$CODE" 2 "asr without --audio"
  run bash "$check" chat --url ftp://example.com
  assert_eq "$CODE" 2 "not an http URL"
  assert_eq "$(calls curl)" "" "no request for invalid arguments"
}

embeddings() { # three JSON arrays, the vectors of the three inputs in order
  printf '{"data":[{"index":2,"embedding":%s},{"index":0,"embedding":%s},{"index":1,"embedding":%s}]}' "$3" "$1" "$2" >"$TMP/api/embeddings.json"
}

test_embed_checks_dimension_and_similarity() {
  api_stub
  embeddings '[1,0,0,0]' '[0.9,0.1,0,0]' '[0,0,1,0]'
  run bash "$check" embed --url "$base" --model m --dimension 4
  assert_eq "$CODE" 0 "exit code: $OUT $ERR"
  assert_eq "$OUT" "PASS embed: 3 vectors of 4 dimensions; similar pair 0.994 > unrelated pair 0.000"
  assert_eq "$(request '.input | length')" 3
  run bash "$check" embed --url "$base" --model m --dimension 4096
  assert_eq "$OUT" "FAIL embed: dimension 4, expected 4096"
}

test_embed_fails_on_zero_vector() {
  api_stub
  embeddings '[1,0,0,0]' '[0.9,0.1,0,0]' '[0,0,0,0]'
  run bash "$check" embed --url "$base" --model m
  assert_eq "$CODE" 1 "exit code"
  assert_eq "$OUT" "FAIL embed: vector 3 is all zeros"
}

test_embed_fails_when_unrelated_text_is_closer() {
  api_stub
  embeddings '[1,0,0,0]' '[0,0,1,0]' '[0.9,0.1,0,0]'
  run bash "$check" embed --url "$base" --model m
  assert_eq "$CODE" 1 "exit code"
  assert_eq "$OUT" "FAIL embed: the unrelated text is as close as the similar one (0.994 >= 0.000)"
}

rerank_scores() { # three scores, for documents 1, 2 and 3; listed in a shuffled order
  printf '{"results":[{"index":1,"relevance_score":%s},{"index":2,"relevance_score":%s},{"index":0,"relevance_score":%s}]}' "$2" "$3" "$1" >"$TMP/api/rerank.json"
}

test_rerank_passes_when_relevant_document_wins() {
  api_stub
  rerank_scores 0.01 0.97 0.002
  run bash "$check" rerank --url "$base" --model m
  assert_eq "$CODE" 0 "exit code: $OUT $ERR"
  assert_eq "$OUT" "PASS rerank: the relevant document ranked first (scores: 0.01,0.97,0.002)"
  assert_eq "$(request '.documents[1]')" '"Paris is the capital and largest city of France."'
  assert_contains "$(calls curl)" "$base/rerank"
}

test_rerank_fails_on_input_order() {
  api_stub
  rerank_scores 0.9 0.5 0.1
  run bash "$check" rerank --url "$base" --model m
  assert_eq "$CODE" 1 "exit code"
  assert_eq "$OUT" "FAIL rerank: document 1 ranked first; the relevant one is document 2 (scores: 0.9,0.5,0.1)"
}

test_rerank_fails_when_scores_are_equal() {
  api_stub
  rerank_scores 0.5 0.5 0.5
  run bash "$check" rerank --url "$base" --model m
  assert_eq "$OUT" "FAIL rerank: every document got the same score"
}

test_asr_passes_when_expected_words_are_present() {
  api_stub
  printf 'RIFF' >"$TMP/clip.wav"
  printf '{"text":"The quick brown fox jumps over the lazy dog."}' >"$TMP/api/transcriptions.json"
  run bash "$check" asr --url "$base" --model whisper --audio "$TMP/clip.wav" --expect "the quick brown fox jumps over the lazy dog"
  assert_eq "$CODE" 0 "exit code: $OUT $ERR"
  assert_eq "$OUT" 'PASS asr: "The quick brown fox jumps over the lazy dog." in 2.00 s'
  assert_contains "$(calls curl)" "$(printf -- '-F\tfile=@%s/clip.wav\t--form-string\tmodel=whisper' "$TMP")"
  assert_contains "$(calls curl)" "$base/audio/transcriptions"
}

test_asr_fails_when_words_are_missing() {
  api_stub
  printf 'RIFF' >"$TMP/clip.wav"
  printf '{"text":"The quick brown cat."}' >"$TMP/api/transcriptions.json"
  run bash "$check" asr --url "$base" --model whisper --audio "$TMP/clip.wav" --expect "the quick brown fox jumps over the lazy dog"
  assert_eq "$CODE" 1 "exit code"
  assert_eq "$OUT" 'FAIL asr: words missing from the transcript: fox jumps over lazy dog (heard: "The quick brown cat.")'
}

# A reply is data: nothing in it may reach the shell as code (final review, critical 1).
test_rerank_index_never_reaches_the_shell() {
  api_stub
  printf '{"results":[{"index":"BASH_VERSINFO[$(touch${IFS}%s/PWNED)]","relevance_score":0.9},{"index":0,"relevance_score":0.1},{"index":2,"relevance_score":0.2}]}' "$TMP" >"$TMP/api/rerank.json"
  run bash "$check" rerank --url "$base" --model m
  assert_eq "$([ -e "$TMP/PWNED" ] && echo ran || echo safe)" safe "a command inside the reply ran on this machine"
  assert_eq "$CODE" 1 "exit code: $OUT $ERR"
  assert_eq "$OUT" "FAIL rerank: the results must name documents 0, 1 and 2 by number, once each"
}

test_rerank_fails_on_scores_that_are_not_numbers() {
  api_stub
  rerank_scores '"high"' 0.97 0.002
  run bash "$check" rerank --url "$base" --model m
  assert_eq "$CODE" 1 "exit code: $OUT $ERR"
  assert_eq "$OUT" "FAIL rerank: every relevance_score must be a number"
}

test_embed_fails_on_vectors_that_are_not_numbers() {
  api_stub
  embeddings '"AAAAAAAA"' '[0.9,0.1,0,0]' '[0,0,1,0]'
  run bash "$check" embed --url "$base" --model m
  assert_eq "$CODE" 1 "exit code: $OUT $ERR"
  assert_eq "$OUT" "FAIL embed: the embeddings must be arrays of numbers"
}

# A proxy or a web UI at the wrong URL answers 200 with HTML: the check must say so (important 4).
test_a_200_that_is_not_json_fails_with_the_reason() {
  api_stub
  printf '<html>Sign in</html>' >"$TMP/api/chat.json"
  run bash "$check" chat --url "$base" --model m
  assert_eq "$CODE" 1 "chat exit code: $OUT $ERR"
  assert_eq "$OUT" "FAIL chat: the answer is not JSON: <html>Sign in</html>"
  printf '1234' >"$TMP/digits.png"
  run bash "$check" vision --url "$base" --model m --image "$TMP/digits.png" --expect 1234
  assert_eq "$OUT" "FAIL vision: the answer is not JSON: <html>Sign in</html>"
  printf 'RIFF' >"$TMP/clip.wav"
  printf '<html>Sign in</html>' >"$TMP/api/transcriptions.json"
  run bash "$check" asr --url "$base" --model m --audio "$TMP/clip.wav" --expect hello
  assert_eq "$OUT" "FAIL asr: the answer is not JSON: <html>Sign in</html>"
  printf '<html>Sign in</html>' >"$TMP/api/models.json"
  run bash "$check" chat --url "$base"
  assert_eq "$CODE" 1 "discovery exit code: $OUT $ERR"
  assert_eq "$OUT" "FAIL chat: the answer of $base/models is not JSON: <html>Sign in</html>"
}

test_chat_survives_usage_that_is_not_a_number() {
  api_stub
  chat_reply '{"city":"Paris","population_millions":2.1}' '"many"'
  run bash "$check" chat --url "$base" --model m
  assert_eq "$CODE" 0 "exit code: $OUT $ERR"
  assert_contains "$OUT" "in 2.00 s, 0.0 tokens/s"
}

# curl must not read ~/.curlrc, which may hold credentials or a proxy (minor 3).
test_curl_never_reads_a_curlrc() {
  api_stub
  chat_reply '{"city":"Paris","population_millions":2.1}'
  run bash "$check" chat --url "$base"
  assert_eq "$CODE" 0 "exit code: $OUT $ERR"
  assert_every_line "$(calls curl | cut -f2)" "-q"
}

# The image travels in a file, not as an argument: Linux caps one argument at 128 KiB (minor 9).
test_vision_sends_a_large_image() {
  api_stub
  head -c 1200000 /dev/zero >"$TMP/large.png"
  chat_reply 'The number is 4821.'
  run bash "$check" vision --url "$base" --model m --image "$TMP/large.png" --expect 4821
  assert_eq "$CODE" 0 "exit code: $OUT $ERR"
  assert_eq "$OUT" "PASS vision: read 4821 from the test image in 2.00 s"
  assert_eq "$(jq -r '.messages[0].content[1].image_url.url | length' "$TMP/request.json")" 1600022
}

run_tests "$@"
