#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail

checker="$(cd "$(dirname "$0")/.." && pwd)/check-flutter-version.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fail() { echo "FAIL: $1" >&2; exit 1; }

fake_flutter() { # version -> path of a fake flutter that reports it
  printf '#!/usr/bin/env bash\necho '"'"'{"frameworkVersion":"%s","channel":"stable","dartSdkVersion":"3.14.0"}'"'"'\n' "$1" > "$tmp/flutter-$1"
  chmod +x "$tmp/flutter-$1"
  echo "$tmp/flutter-$1"
}

printf '{"flutter": "3.50.1"}\n' > "$tmp/.fvmrc"

out="$(FLUTTER="$(fake_flutter 3.50.1)" bash "$checker" "$tmp/.fvmrc")" || fail "matching version must pass: $out"
[ "$out" = "flutter 3.50.1 ok" ] || fail "unexpected output: $out"

set +e
out="$(FLUTTER="$(fake_flutter 3.47.9)" bash "$checker" "$tmp/.fvmrc" 2>&1)"; code=$?
set -e
[ "$code" -eq 1 ] || fail "a different version must exit 1, got $code"
[ "$out" = "flutter 3.47.9 found, apps/.fvmrc pins 3.50.1" ] || fail "mismatch message: $out"

set +e
out="$(FLUTTER="$tmp/no-such-flutter" bash "$checker" "$tmp/.fvmrc" 2>&1)"; code=$?
set -e
[ "$code" -eq 1 ] || fail "a missing flutter must exit 1, got $code"
[ "$out" = "flutter not found; install Flutter 3.50.1 (see apps/README.md)" ] || fail "missing message: $out"

printf '{}\n' > "$tmp/.fvmrc"
set +e
out="$(FLUTTER="$(fake_flutter 3.50.1)" bash "$checker" "$tmp/.fvmrc" 2>&1)"; code=$?
set -e
[ "$code" -eq 2 ] || fail "a .fvmrc without a version must exit 2, got $code"
[ "$out" = 'apps/.fvmrc has no "flutter" version' ] || fail "no-version message: $out"

echo "PASS"
