#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Checks that an OpenAI-compatible endpoint, local or in the cloud, does one SFM function well
# enough. Prints one line, "PASS <function>: ..." or "FAIL <function>: ...".
# Exit: 0 pass, 1 fail, 2 usage error.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
# shellcheck source=infra/models/scripts/lib.sh
. "$here/lib.sh"

usage() {
  cat >&2 <<'EOF'
usage: check.sh <chat|vision|embed|rerank|asr> --url BASE_URL [options]
  --url URL          API base with its version, e.g. http://192.0.2.10:8000/v1
  --model NAME       model id (default: the first one that GET /models lists)
  --key-env VAR      send the API key held in environment variable VAR
  --timeout SECONDS  per request (default 300)
  --path ROUTE       route under the base (defaults: /chat/completions, /embeddings,
                     /rerank, /audio/transcriptions)
  --extra-body JSON  merged into JSON requests, e.g. '{"chat_template_kwargs":{"enable_thinking":false}}'
  chat:    --min-tps N               fail below N generated tokens per second
  vision:  --image PNG --expect DIGITS  (default: a generated image with a random number)
  embed:   --dimension N             expected vector size
  asr:     --audio FILE --expect TEXT   every word of TEXT must be in the transcript
EOF
  exit 2
}

[ "$#" -ge 1 ] || usage
fn="$1"
shift
case "$fn" in chat | vision | embed | rerank | asr) ;; *) usage ;; esac
url="" model="" key_env="" timeout=300 route="" extra="{}" min_tps="" image="" expect="" dimension="" audio=""
while [ "$#" -gt 0 ]; do
  [ "$#" -ge 2 ] || usage
  case "$1" in
    --url) url="${2%/}" ;;
    --model) model="$2" ;;
    --key-env) key_env="$2" ;;
    --timeout) timeout="$2" ;;
    --path) route="$2" ;;
    --extra-body) extra="$2" ;;
    --min-tps) min_tps="$2" ;;
    --image) image="$2" ;;
    --expect) expect="$2" ;;
    --dimension) dimension="$2" ;;
    --audio) audio="$2" ;;
    *) usage ;;
  esac
  shift 2
done
case "$url" in http://?* | https://?*) ;; *) die 2 "--url must be an http(s) URL" ;; esac
case "$timeout" in "" | *[!0-9]*) die 2 "--timeout must be a number of seconds" ;; esac
if [ -n "$min_tps" ] && ! [[ "$min_tps" =~ ^[0-9]+([.][0-9]+)?$ ]]; then die 2 "--min-tps must be a number"; fi
case "$dimension" in *[!0-9]*) die 2 "--dimension must be a number" ;; esac
need curl jq
printf '%s' "$extra" | jq -e 'type == "object"' >/dev/null 2>&1 || die 2 "--extra-body must be a JSON object"
case "$fn" in
  asr)
    [ -n "$audio" ] && [ -n "$expect" ] || die 2 "asr needs --audio FILE and --expect TEXT"
    [ -f "$audio" ] || die 2 "no such audio file: $audio"
    ;;
  vision)
    if [ -n "$image" ] && { [ ! -f "$image" ] || [ -z "$expect" ]; }; then
      die 2 "--image needs an existing PNG and --expect DIGITS"
    fi
    ;;
esac

key=""
if [ -n "$key_env" ]; then
  case "$key_env" in *[!A-Za-z0-9_]*) die 2 "--key-env takes the name of an environment variable" ;; esac
  key="${!key_env:-}"
  [ -n "$key" ] || die 2 "environment variable $key_env is empty"
fi

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
pass() { printf 'PASS %s: %s\n' "$fn" "$*"; exit 0; }
reject() { printf 'FAIL %s: %s\n' "$fn" "$*"; exit 1; }

# call ROUTE [CURL_ARGS...]: requests BASE+ROUTE. The key reaches curl as a config file on stdin,
# so it is never on a command line. The body lands in $work/body; sets seconds.
call() {
  local target="$url$1" meta status
  shift
  meta="$(
    if [ -n "$key" ]; then printf 'header = "Authorization: Bearer %s"\n' "$key"; fi |
      curl -q -sS --max-time "$timeout" -K - -o "$work/body" -w '%{http_code} %{time_total}' "$@" "$target"
  )" || reject "no answer from $target"
  status="${meta%% *}"
  seconds="$(awk -v s="${meta#* }" 'BEGIN { printf "%.2f", s }')"
  [ "$status" = 200 ] || reject "HTTP $status from $target: $(head -c 300 "$work/body")"
}
# post_json ROUTE REQUEST_FILE: posts the request with --extra-body merged in.
post_json() {
  printf '%s' "$extra" >"$work/extra.json"
  jq -s '.[0] * .[1]' "$2" "$work/extra.json" >"$work/request.json"
  call "$1" -H 'Content-Type: application/json' --data-binary "@$work/request.json"
}
# reply_text: the content of the first choice; fails when the answer is not JSON.
reply_text() { jq -r '(.choices[0].message.content)? // empty' "$work/body" 2>/dev/null; }
not_json() { reject "the answer is not JSON: $(head -c 200 "$work/body")"; }

if [ -z "$model" ]; then
  call /models
  model="$(jq -r '(.data[0].id)? // empty' "$work/body" 2>/dev/null)" ||
    reject "the answer of $url/models is not JSON: $(head -c 200 "$work/body")"
  [ -n "$model" ] || reject "$url/models lists no model; pass --model"
fi


check_chat() {
  jq -n --arg m "$model" '{model: $m, temperature: 0, max_tokens: 4096,
    messages: [{role: "system", content: "You reply with JSON only."},
               {role: "user", content: "Which city is the capital of France, and what is its population in millions?"}],
    response_format: {type: "json_schema", json_schema: {name: "capital", strict: true, schema: {
      type: "object", additionalProperties: false, required: ["city", "population_millions"],
      properties: {city: {type: "string"}, population_millions: {type: "number"}}}}}}' >"$work/base.json"
  post_json "${route:-/chat/completions}" "$work/base.json"
  local content city tps
  content="$(reply_text)" || not_json
  case "$content" in *"<think>"* | *"</think>"*) reject "reasoning leaked into the reply content; serve the model with a reasoning parser" ;; esac
  printf '%s' "$content" | jq -e 'type == "object"' >/dev/null 2>&1 ||
    reject "the reply is not a JSON object: $(printf '%s' "$content" | head -c 200)"
  printf '%s' "$content" | jq -e '(.city | type) == "string" and (.population_millions | type) == "number"' >/dev/null ||
    reject "the reply does not follow the schema: $content"
  city="$(printf '%s' "$content" | jq -r .city | tr '[:upper:]' '[:lower:]')"
  case "$city" in *paris*) ;; *) reject "city is '$city', expected Paris" ;; esac
  tps="$(jq -r --arg s "$seconds" '((.usage.completion_tokens)? // 0 | if type == "number" then . else 0 end) as $t
    | ($s | tonumber) as $d | if $d > 0 then $t / $d else 0 end' "$work/body" | awk '{ printf "%.1f", $1 }')"
  if [ -n "$min_tps" ] && awk -v a="$tps" -v b="$min_tps" 'BEGIN { exit !(a < b) }'; then
    reject "$tps tokens/s is below $min_tps (the reply itself was valid)"
  fi
  pass "JSON schema reply $(printf '%s' "$content" | jq -c .) in $seconds s, $tps tokens/s"
}

check_vision() {
  if [ -z "$image" ]; then
    need python3
    expect="$((RANDOM % 9000 + 1000))"
    image="$work/number.png"
    python3 "$here/make-test-image.py" "$expect" "$image" || die 1 "could not draw the test image"
  fi
  # The image goes through a file: Linux caps a single argument at 128 KiB.
  base64 <"$image" | tr -d '\n' >"$work/image.b64"
  jq -n --arg m "$model" --rawfile b64 "$work/image.b64" '{model: $m,
    temperature: 0, max_tokens: 4096, messages: [{role: "user", content: [
      {type: "text", text: "What number is written in this image? Reply with the digits only."},
      {type: "image_url", image_url: {url: ("data:image/png;base64," + $b64)}}]}]}' >"$work/base.json"
  post_json "${route:-/chat/completions}" "$work/base.json"
  local answer
  answer="$(reply_text)" || not_json
  case "$(printf '%s' "$answer" | tr -cd '0-9')" in *"$expect"*) pass "read $expect from the test image in $seconds s" ;; esac
  reject "expected $expect, the model answered: $(printf '%s' "$answer" | head -c 120)"
}

check_embed() {
  jq -n --arg m "$model" '{model: $m, input: ["The cat sits on the mat.", "A cat is sitting on a mat.",
    "Quarterly revenue grew by eight percent."]}' >"$work/base.json"
  post_json "${route:-/embeddings}" "$work/base.json"
  local verdict near far
  verdict="$(jq -r 'def dot(a; b): [a, b] | transpose | map(.[0] * .[1]) | add;
    [(.data | if type == "array" then . else [] end) | map(objects) | sort_by(.index)[] | .embedding] as $v
    | if ($v | length) != 3 then "count \($v | length)"
      elif any($v[]; type != "array") or any($v[][]?; type != "number") then "types"
      elif ([$v[] | length] | unique | length) != 1 then "sizes"
      else ([range(0; 3) | select(all($v[.][]; . == 0))] | first // -1) as $zero
        | if $zero >= 0 then "zero \($zero + 1)"
          else (dot($v[0]; $v[0]) | sqrt) as $a | (dot($v[1]; $v[1]) | sqrt) as $b | (dot($v[2]; $v[2]) | sqrt) as $c
            | "ok \($v[0] | length) \(dot($v[0]; $v[1]) / ($a * $b)) \(dot($v[0]; $v[2]) / ($a * $c))"
          end
      end' "$work/body" 2>/dev/null)" || reject "the answer is not JSON: $(head -c 200 "$work/body")"
  # shellcheck disable=SC2086 # the verdict is a list of words on purpose
  set -- $verdict
  case "$1" in
    count) reject "expected 3 vectors, got $2" ;;
    types) reject "the embeddings must be arrays of numbers" ;;
    sizes) reject "the vectors do not all have the same size" ;;
    zero) reject "vector $2 is all zeros" ;;
  esac
  if [ -n "$dimension" ] && [ "$2" != "$dimension" ]; then reject "dimension $2, expected $dimension"; fi
  near="$(awk -v x="$3" 'BEGIN { printf "%.3f", x }')"
  far="$(awk -v x="$4" 'BEGIN { printf "%.3f", x }')"
  awk -v a="$3" -v b="$4" 'BEGIN { exit !(a > b) }' ||
    reject "the unrelated text is as close as the similar one ($far >= $near)"
  pass "3 vectors of $2 dimensions; similar pair $near > unrelated pair $far"
}

check_rerank() {
  jq -n --arg m "$model" '{model: $m, query: "What is the capital of France?", documents: [
    "Bananas are rich in potassium and fiber.", "Paris is the capital and largest city of France.",
    "Mount Everest is the highest mountain on Earth."]}' >"$work/base.json"
  post_json "${route:-/rerank}" "$work/base.json"
  local verdict
  # Every word of the verdict is made by jq from checked numbers: nothing of the reply reaches the shell.
  verdict="$(jq -r '[(.results | if type == "array" then .[] else empty end) | objects
      | {i: .index, s: .relevance_score}] as $r
    | if ($r | length) != 3 then "count \($r | length)"
      elif ([$r[].i] | sort) != [0, 1, 2] then "indexes"
      elif any($r[]; (.s | type) != "number") then "scores"
      elif ([$r[].s] | unique | length) == 1 then "equal"
      else "top \($r | max_by(.s) | .i + 1) \([$r | sort_by(.i)[] | .s | tostring] | join(","))"
      end' "$work/body" 2>/dev/null)" || reject "the answer is not JSON: $(head -c 200 "$work/body")"
  # shellcheck disable=SC2086 # the verdict is a list of words on purpose
  set -- $verdict
  case "$1" in
    count) reject "expected 3 results, got $2" ;;
    indexes) reject "the results must name documents 0, 1 and 2 by number, once each" ;;
    scores) reject "every relevance_score must be a number" ;;
    equal) reject "every document got the same score" ;;
  esac
  [ "$2" = 2 ] || reject "document $2 ranked first; the relevant one is document 2 (scores: $3)"
  pass "the relevant document ranked first (scores: $3)"
}

# words TEXT: TEXT in lower case, with every character other than a-z and 0-9 turned into a space.
words() { printf '%s' "$1" | tr '[:upper:]' '[:lower:]' | tr -c 'a-z0-9' ' '; }

check_asr() {
  call "${route:-/audio/transcriptions}" -F "file=@$audio" --form-string "model=$model" --form-string "response_format=json"
  local text heard missing="" word
  text="$(jq -r '(.text)? // empty' "$work/body" 2>/dev/null)" || not_json
  heard=" $(words "$text" | tr -s ' ') "
  for word in $(words "$expect"); do
    case "$heard" in *" $word "*) ;; *) missing="$missing $word" ;; esac
  done
  if [ -n "$missing" ]; then reject "words missing from the transcript:$missing (heard: \"$text\")"; fi
  pass "\"$text\" in $seconds s"
}

"check_$fn"
