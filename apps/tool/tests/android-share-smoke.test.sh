#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# android-share-smoke.sh against a fake adb whose answers go on after the line the smoke looks for,
# as a real query-activities or logcat does: a check that stops reading early must not turn the
# writer's SIGPIPE into a failure under pipefail.
set -euo pipefail

script="$(cd "$(dirname "$0")/.." && pwd)/android-share-smoke.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fail() { echo "FAIL: $1" >&2; exit 1; }

mkdir -p "$tmp/bin"
# The fake answers logcat with what SfmShare logs for the last intent sent, as the app does.
cat >"$tmp/bin/adb" <<'FAKE'
#!/usr/bin/env bash
echo "$*" >>"$FAKE_ADB_LOG"
# more <line>: the rest of a long answer, written once a reader that stops at the first line is gone.
more() { sleep 0.2; for i in $(seq 1 2000); do echo "$1 $i"; done; }
state="$FAKE_ADB_LOG.last"
case "$*" in
  "shell cmd package query-activities"*) echo "com.syvoray.sfm/.MainActivity"; more "com.example.other/.Share" ;;
  "logcat -c") rm -f "$state" ;;
  "shell am start"*) echo "$*" >"$state" ;;
  "logcat -d"*)
    last="$(cat "$state" 2>/dev/null || true)"
    case "$last" in
      *"-f 0x00100000"*) echo "I SfmShare: ignored a share reopened from Recents" ;;
      *file://*) echo "W SfmShare: refused 1 item(s)" ;;
      *"-n com.syvoray.sfm/.MainActivity"*) echo "I SfmShare: 1 batch(es) waiting" ;;
      *android.intent.action.SEND*) echo "I SfmShare: queued 1 item(s)" ;;
    esac
    more "I SfmShare: idle"
    ;;
esac
FAKE
chmod +x "$tmp/bin/adb"
export PATH="$tmp/bin:$PATH" FAKE_ADB_LOG="$tmp/adb.log"

out="$(bash "$script" "$tmp/sfm.apk" 2>&1)" || fail "exit $?: $out"
grep -qx 'android-share-smoke: passed' <<<"$out" || fail "output: $out"
# In this order: a clean install, a share, the process killed and started again, a share reopened
# from Recents, a file:// stream.
expected='install -r .*/sfm.apk
shell pm clear com.syvoray.sfm
shell am start -W -a android.intent.action.SEND -t text/plain --es android.intent.extra.TEXT sfm-share-smoke -p com.syvoray.sfm
shell am force-stop com.syvoray.sfm
shell am start -W -n com.syvoray.sfm/.MainActivity
shell am start -W -f 0x00100000 -a android.intent.action.SEND -t text/plain --es android.intent.extra.TEXT sfm-share-smoke -p com.syvoray.sfm
shell am start -W -a android.intent.action.SEND -t image/jpeg --eu android.intent.extra.STREAM file:///sdcard/sfm-share-smoke.jpg -p com.syvoray.sfm'
actual="$(grep -e '^install' -e '^shell pm' -e '^shell am' "$tmp/adb.log")"
[ "$(wc -l <<<"$actual")" -eq "$(wc -l <<<"$expected")" ] || fail "adb calls: $actual"
paste -d '\n' <(echo "$expected") <(echo "$actual") | while IFS= read -r want && IFS= read -r got; do
  [[ "$got" =~ ^$want$ ]] || fail "expected '$want', got '$got'"
done

# A step whose log line never comes fails, naming the step.
cat >"$tmp/bin/adb" <<'FAKE'
#!/usr/bin/env bash
case "$*" in
  "shell cmd package query-activities"*) echo "com.syvoray.sfm/.MainActivity" ;;
  "logcat -d"*) echo "I SfmShare: queued 1 item(s)" ;;
esac
FAKE
set +e
out="$(SFM_SMOKE_WAIT=2 bash "$script" "$tmp/sfm.apk" 2>&1)"
code=$?
set -e
[ "$code" -eq 1 ] || fail "a missing log line: exit $code"
grep -q 'FAIL: the shared text did not survive' <<<"$out" || fail "missing log line: $out"
echo "PASS"
