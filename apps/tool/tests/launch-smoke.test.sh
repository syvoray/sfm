#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail

script="$(cd "$(dirname "$0")/.." && pwd)/launch-smoke.sh"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
fail() { echo "FAIL: $1" >&2; exit 1; }

# A fake flutter that does over the network what launch_test.dart does: fetch the URL it was given.
mkdir -p "$tmp/bin"
cat >"$tmp/bin/flutter" <<'FAKE'
#!/usr/bin/env bash
echo "$PWD $*" >"$FAKE_FLUTTER_LOG"
for arg in "$@"; do
  case "$arg" in
    --dart-define=SFM_SMOKE_URL=*) url="${arg#--dart-define=SFM_SMOKE_URL=}" ;;
    --dart-define=SFM_SMOKE_SIZE=*) size="${arg#--dart-define=SFM_SMOKE_SIZE=}" ;;
  esac
done
# 10.0.2.2 is how the Android emulator names this machine.
[ "$(curl -fsS "${url/10.0.2.2/127.0.0.1}" | wc -c | tr -d ' ')" = "$size" ]
FAKE
cat >"$tmp/bin/xvfb-run" <<'FAKE'
#!/usr/bin/env bash
echo "xvfb-run $*" >"$FAKE_XVFB_LOG"
[ "$1" = -a ] && shift
exec "$@"
FAKE
cat >"$tmp/bin/dbus-run-session" <<'FAKE'
#!/usr/bin/env bash
echo "dbus-run-session $*" >"$FAKE_DBUS_LOG"
[ "$1" = -- ] && shift
exec "$@"
FAKE
chmod +x "$tmp/bin/flutter" "$tmp/bin/xvfb-run" "$tmp/bin/dbus-run-session"
export PATH="$tmp/bin:$PATH" FAKE_FLUTTER_LOG="$tmp/flutter.log" FAKE_XVFB_LOG="$tmp/xvfb.log" \
  FAKE_DBUS_LOG="$tmp/dbus.log"

out="$(bash "$script" macos)" || fail "exit $?: $(cat "$tmp/flutter.log" 2>/dev/null)"
[ "$out" = "launch-smoke: macos passed" ] || fail "output: $out"
log="$(cat "$tmp/flutter.log")"
for part in '/apps/macos ' 'drive --profile ' '--driver=test_driver/integration_test.dart' \
  '--target=integration_test/launch_test.dart' '-d macos ' '--dart-define=SFM_SMOKE_URL=http://127.0.0.1:' \
  '--dart-define=SFM_SMOKE_SIZE=1048576'; do
  grep -qF -- "$part" <<<"$log" || fail "the flutter drive call lacks '$part': $log"
done
port="$(sed -n 's|.*SMOKE_URL=http://127.0.0.1:\([0-9]*\)/.*|\1|p' <<<"$log")"
if curl -fsS "http://127.0.0.1:$port/smoke.bin" >/dev/null 2>&1; then fail "the server must stop with the script"; fi

# Android: the emulator reaches this machine as 10.0.2.2; the device can be chosen.
out="$(SFM_ANDROID_DEVICE=emulator-5556 bash "$script" android)" || fail "android exit $?"
[ "$out" = "launch-smoke: android passed" ] || fail "android output: $out"
log="$(cat "$tmp/flutter.log")"
for part in '/apps/android ' 'drive --profile ' '-d emulator-5556 ' '--dart-define=SFM_SMOKE_URL=http://10.0.2.2:'; do
  grep -qF -- "$part" <<<"$log" || fail "the android call lacks '$part': $log"
done

# Linux: inside a virtual display, with a session bus of its own (libsecret and notifications
# talk over D-Bus). The other platforms need neither.
[ ! -e "$tmp/dbus.log" ] || fail "only linux runs in dbus-run-session: $(cat "$tmp/dbus.log")"
out="$(bash "$script" linux)" || fail "linux exit $?"
[ "$out" = "launch-smoke: linux passed" ] || fail "linux output: $out"
grep -qF -- 'dbus-run-session -- xvfb-run -a flutter drive --profile ' "$tmp/dbus.log" \
  || fail "linux must run in dbus-run-session: $(cat "$tmp/dbus.log" 2>/dev/null)"
grep -qF -- 'xvfb-run -a flutter drive --profile ' "$tmp/xvfb.log" || fail "linux must run in xvfb-run: $(cat "$tmp/xvfb.log")"
grep -qF -- '/apps/linux ' "$tmp/flutter.log" || fail "linux runs in apps/linux: $(cat "$tmp/flutter.log")"

set +e
bash "$script" web >/dev/null 2>&1
code=$?
set -e
[ "$code" -eq 2 ] || fail "an unknown platform must exit 2, got $code"
echo "PASS"
