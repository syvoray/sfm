#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail

script="$(cd "$(dirname "$0")/.." && pwd)/attach-release.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fail() { echo "FAIL: $1" >&2; exit 1; }

# A fake gh: "release view" succeeds only when $tmp/release-exists is there; every call is logged.
mkdir -p "$tmp/bin" "$tmp/dist"
cat >"$tmp/bin/gh" <<'FAKE'
#!/usr/bin/env bash
echo "$*" >>"$FAKE_GH_LOG"
if [ "$1 $2" = "release view" ]; then [ -f "$FAKE_GH_STATE/release-exists" ]; exit; fi
if [ "$1 $2" = "release create" ]; then exit 99; fi
exit 0
FAKE
chmod +x "$tmp/bin/gh"
export PATH="$tmp/bin:$PATH" FAKE_GH_LOG="$tmp/gh.log" FAKE_GH_STATE="$tmp"
printf 'apk' >"$tmp/dist/sfm-1.2.3-android.apk"
printf 'dmg' >"$tmp/dist/sfm-1.2.3-macos.dmg"

# No release: wait, then fail with a message naming the tag and who creates it; never create it.
set +e
err="$(SFM_RELEASE_WAIT_SECONDS=0 bash "$script" v1.2.3 "$tmp/dist" 2>&1 >/dev/null)"
code=$?
set -e
[ "$code" -eq 1 ] || fail "missing release: expected exit 1, got $code"
grep -q 'release v1.2.3 does not exist' <<<"$err" || fail "message: $err"
grep -q 'server release workflow' <<<"$err" || fail "message must say who creates the release: $err"
if grep -q 'release create' "$tmp/gh.log"; then fail "the script must never create the release"; fi

# The release appears while waiting: every package and the checksum file are uploaded.
: >"$tmp/gh.log"
( sleep 1; touch "$tmp/release-exists" ) &
out="$(SFM_RELEASE_WAIT_SECONDS=10 SFM_RELEASE_POLL_SECONDS=1 bash "$script" v1.2.3 "$tmp/dist")"
wait
[ "$out" = "attach-release: attached 2 package(s) to v1.2.3" ] || fail "output: $out"
upload="$(grep '^release upload' "$tmp/gh.log")"
for name in sfm-1.2.3-android.apk sfm-1.2.3-macos.dmg SHA256SUMS-apps.txt; do
  grep -q "$name" <<<"$upload" || fail "$name not uploaded: $upload"
done
grep -q -- '--clobber' <<<"$upload" || fail "a rerun must replace earlier uploads"
grep -q 'sfm-1.2.3-macos.dmg$' "$tmp/dist/SHA256SUMS-apps.txt" || fail "checksums: $(cat "$tmp/dist/SHA256SUMS-apps.txt")"
[ "$(wc -l <"$tmp/dist/SHA256SUMS-apps.txt" | tr -d ' ')" = 2 ] || fail "the checksum file must not list itself"

# Nothing to attach is an error of its own, before any wait.
mkdir "$tmp/empty"
set +e
SFM_RELEASE_WAIT_SECONDS=0 bash "$script" v1.2.3 "$tmp/empty" >/dev/null 2>&1
code=$?
set -e
[ "$code" -eq 2 ] || fail "no packages: expected exit 2, got $code"
echo "PASS"
