#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# On a running emulator: installs <apk> with no data of an earlier run and checks the share intake:
# shares from other apps resolve to SFM and reach the inbox on disk, a share waits there through a
# process death, a share reopened from Recents is not taken twice, and a file:// stream is
# refused. Usage: android-share-smoke.sh <apk>
# SFM_SMOKE_WAIT: seconds to wait for each log line (default 30).
set -euo pipefail

apk="${1:?usage: android-share-smoke.sh <apk>}"
package=com.syvoray.sfm
wait="${SFM_SMOKE_WAIT:-30}"
fail() { echo "FAIL: $1" >&2; exit 1; }

# Each answer is read whole before grep looks at it: grep -q stops at the first match, and under
# pipefail the SIGPIPE of an adb still writing into the pipe would count as a failure.

# logged <text>: true once SfmShare has logged <text> since the last logcat -c.
logged() {
  local log
  for _ in $(seq 1 "$wait"); do
    log="$(adb logcat -d -s SfmShare:I)"
    if grep -qF -- "$1" <<<"$log"; then return 0; fi
    sleep 1
  done
  return 1
}

# share <am start arguments>...: sends an intent to the app after clearing the log.
share() {
  adb logcat -c
  adb shell am start -W "$@" >/dev/null
}

adb install -r "$apk" >/dev/null
adb shell pm clear "$package" >/dev/null

# activities <action> <type>: the components that receive this action for this type.
activities() {
  adb shell cmd package query-activities --components -a "android.intent.action.$1" -t "$2"
}

echo "step: share intent resolves to the app"
for type in text/plain image/jpeg application/pdf; do
  found="$(activities SEND "$type")"
  grep -q "^$package/" <<<"$found" || fail "SEND of $type does not resolve to $package"
done
found="$(activities SEND_MULTIPLE 'image/*')"
grep -q "^$package/" <<<"$found" || fail "SEND_MULTIPLE does not resolve to $package"

text=(-a android.intent.action.SEND -t text/plain --es android.intent.extra.TEXT sfm-share-smoke
  -p "$package")

echo "step: a shared text reaches the share inbox"
share "${text[@]}"
logged 'queued 1 item(s)' || fail "SfmShare never logged 'queued 1 item(s)'"

echo "step: the share waits on disk through a process death"
adb shell am force-stop "$package"
share -n "$package/.MainActivity"
logged '1 batch(es) waiting' || fail "the shared text did not survive the process"

echo "step: a share reopened from Recents is not taken again"
share -f 0x00100000 "${text[@]}"
logged 'ignored a share reopened from Recents' || fail "a share from Recents was taken again"

echo "step: a file:// stream is refused"
share -a android.intent.action.SEND -t image/jpeg --eu android.intent.extra.STREAM \
  file:///sdcard/sfm-share-smoke.jpg -p "$package"
logged 'refused 1 item(s)' || fail "a file:// stream was not refused"

echo "android-share-smoke: passed"
