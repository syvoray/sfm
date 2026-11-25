#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
# shellcheck source=infra/models/tests/helpers.sh
. "$(dirname "$0")/helpers.sh"

guides="ollama.md lm-studio.md llamacpp-metal.md whisper.md"
markdown() { (cd "$KIT" && find . -name '*.md' | sed 's|^\./||' | sort); }

test_guides_have_the_required_sections() {
  local g h
  for g in $guides; do
    [ -f "$KIT/docs/$g" ] || { fail "missing docs/$g"; continue; }
    case "$(head -n 1 "$KIT/docs/$g")" in "# "?*) ;; *) fail "docs/$g must start with a '# ' title" ;; esac
    for h in "## Install" "## Models" "## Start" "## Check" "## Connect SFM"; do
      grep -qx "$h" "$KIT/docs/$g" || fail "docs/$g has no '$h' section"
    done
  done
}

test_guides_name_the_recommended_models() {
  assert_contains "$(cat "$KIT/docs/ollama.md")" "ollama pull qwen3.5:9b"
  assert_contains "$(cat "$KIT/docs/ollama.md")" "ollama pull qwen3-embedding:8b"
  assert_contains "$(cat "$KIT/docs/ollama.md")" "http://127.0.0.1:11434/v1"
  assert_contains "$(cat "$KIT/docs/lm-studio.md")" "lmstudio-community/Qwen3.5-9B-GGUF"
  assert_contains "$(cat "$KIT/docs/lm-studio.md")" "lms server start --port 1234"
  assert_contains "$(cat "$KIT/docs/llamacpp-metal.md")" "brew install llama.cpp"
  assert_contains "$(cat "$KIT/docs/llamacpp-metal.md")" "ggml-org/Qwen3-ASR-1.7B-GGUF"
  assert_contains "$(cat "$KIT/docs/whisper.md")" "ggml-large-v3-turbo.bin"
  assert_contains "$(cat "$KIT/docs/whisper.md")" "main-arm64-5eaee0cc9024eb9e9a99469199920c8b7f5cb9ec"
}

# The presets of SFM's AI layer (P04), by display name and catalog id, as the setup screen and the
# bootstrap file name them.
test_guides_name_the_sfm_presets() {
  assert_contains "$(cat "$KIT/docs/ollama.md")" "the **Ollama** preset (\`ollama\`)"
  assert_contains "$(cat "$KIT/docs/lm-studio.md")" "the **LM Studio** preset (\`lmstudio\`)"
  assert_contains "$(cat "$KIT/docs/llamacpp-metal.md")" "the **OpenAI-compatible** preset (\`openai-compatible\`)"
  assert_contains "$(cat "$KIT/docs/whisper.md")" "the **whisper.cpp server** preset (\`whispercpp\`) and the URL \`http://<host>:8003\`"
}

test_relative_links_resolve() {
  local md link dir
  for md in $(markdown); do
    dir="$(dirname "$KIT/$md")"
    for link in $(grep -o '](\([^)]*\))' "$KIT/$md" | sed 's/^](//; s/)$//'); do
      case "$link" in http://* | https://* | mailto:* | '#'*) continue ;; esac
      [ -e "$dir/${link%%#*}" ] || fail "$md links to a missing file: $link"
    done
  done
}

test_kit_commands_in_docs_are_real() {
  local md word
  for md in $(markdown); do
    for word in $(grep -o 'check\.sh [a-z]*' "$KIT/$md" | awk '{ print $2 }'); do
      case "$word" in chat | vision | embed | rerank | asr) ;; *) fail "$md: check.sh has no function '$word'" ;; esac
    done
    while read -r _ cmd fn; do
      [ -n "$cmd" ] || continue
      case "$cmd" in up | down | status | logs | pull) ;; *) fail "$md: sfm-models has no command '$cmd'" ;; esac
      case "$fn" in chat | embed | rerank | asr) ;; *) fail "$md: '$fn' is not a function (sfm-models $cmd $fn)" ;; esac
    done <<EOF
$(grep -o 'sfm-models [a-z][a-z]* [a-z][a-z]*' "$KIT/$md" || true)
EOF
  done
}

test_reference_procedure_covers_every_row() {
  local doc="$KIT/docs/reference-topology.md" row
  for row in "## Row 1 — chat and vision on gpu-amd" "## Row 2 — rerank on gpu-amd, and asr in path B" \
    "## Row 3 — embed on gpu-intel, and asr when row 2 used path A" "## Row 4 — the single-machine recipe on the Mac"; do
    grep -qx "$row" "$doc" || fail "reference-topology.md has no '$row'"
  done
  grep -qx '## Pass criteria' "$doc" || fail "reference-topology.md has no '## Pass criteria'"
  assert_eq "$(grep -c '^### Path A$' "$doc")" 4 "a path A per row"
  assert_eq "$(grep -c '^### Path B$' "$doc")" 4 "a path B per row"
  assert_eq "$(grep -c '^### Switch to path B when$' "$doc")" 3 "rows 1 to 3 say when to switch"
}

test_pass_criteria_are_measurable() {
  local doc
  doc="$(cat "$KIT/docs/reference-topology.md" 2>/dev/null || true)"
  assert_contains "$doc" "within 30 minutes of \`sfm-models up\`"
  assert_contains "$doc" "--min-tps 15"
  assert_contains "$doc" "at least 1024 MiB free"
  assert_contains "$doc" "check.sh embed --dimension 4096"
  assert_contains "$doc" "all three runs print \`PASS\`"
}

test_results_template_has_every_field() {
  local tpl="$KIT/validation/results-template.md" field
  assert_eq "$(grep -c -F -- "- Path:" "$tpl")" 4 "a path field in every row"
  for field in "- Image (with digest):" "- Model (repository@revision, file):" \
    "- Loads (time to healthy, log lines of concern):" "- Decision (keep | switch to B | neither) and why:"; do
    assert_eq "$(grep -c -F -- "$field" "$tpl")" 3 "'$field' in rows 1 to 3"
  done
  assert_contains "$(cat "$tpl")" "- Tokens per second (median of the 3 chat runs):"
  assert_contains "$(cat "$tpl")" "## Final topology"
}

test_kit_readme_links_every_tool_and_guide() {
  local readme="$KIT/README.md" item
  [ -f "$readme" ] || { fail "missing infra/models/README.md"; return; }
  for item in sfm-models scripts/inventory.sh scripts/fetch.sh scripts/check.sh scripts/validate-recipes.sh \
    hosts/example.env vllm llamacpp whisper/asr.yml; do
    grep -qF "]($item)" "$readme" || fail "README.md does not link $item"
  done
  for item in $(cd "$KIT/docs" && ls ./*.md | sed 's|^\./||'); do
    grep -qF "](docs/$item)" "$readme" || fail "README.md does not link docs/$item"
  done
  assert_contains "$(cat "$readme")" 'Default ports: `chat` 8000, `embed` 8001, `rerank` 8002, `asr` 8003.'
}

# The owner's services hold the kit's default ports: the procedure checks the URL that `up` printed,
# never a port typed in (final review, important 6).
test_procedure_checks_the_urls_that_up_printed() {
  local doc="$KIT/docs/reference-topology.md"
  assert_eq "$(grep -E -c 'check\.sh [a-z]+ --url "\$(CHAT|RERANK|EMBED|ASR)"' "$doc")" 7 "the checks of rows 1 to 3 with a URL variable"
  assert_eq "$(grep -E -c 'check\.sh [a-z]+ --url [^"]' "$doc")" 0 "checks with a typed URL"
  assert_eq "$(grep -E -c '^SFM_[A-Z]+_PORT=[0-9]' "$doc")" 0 "ports typed into a host-file block"
  assert_contains "$(cat "$doc")" "disk.models_free_gib\` at least 120 on \`gpu-amd\` and 40 on \`gpu-intel\`"
}

run_tests "$@"
