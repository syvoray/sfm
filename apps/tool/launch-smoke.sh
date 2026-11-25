#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Launch smoke test of one platform: serves a file over plain HTTP from this machine, then
# flutter drive runs integration_test/launch_test.dart, which starts the app and downloads that
# file through the platform's transfer service. Android and desktop run in profile mode; the iOS
# simulator runs debug builds only. Usage: launch-smoke.sh <android|ios|macos|windows|linux>
set -euo pipefail

usage="usage: launch-smoke.sh <android|ios|macos|windows|linux>"
platform="${1:?$usage}"
case "$platform" in
  android | ios | macos | windows | linux) ;;
  *) echo "launch-smoke: unknown platform $platform; $usage" >&2; exit 2 ;;
esac
apps="$(cd "$(dirname "$0")/.." && pwd)"
size=1048576
py=python3
case "$(uname -s)" in MINGW* | MSYS*) py=python ;; esac

tmp="$(mktemp -d)"
server=""
cleanup() {
  if [ -n "$server" ]; then
    kill "$server" 2>/dev/null || true
    wait "$server" 2>/dev/null || true
  fi
  rm -rf "${tmp:?}"
}
trap cleanup EXIT

mkdir "$tmp/www"
head -c "$size" /dev/urandom >"$tmp/www/smoke.bin"
# Make the log available before the parent starts polling for the listening port.
: >"$tmp/server.log"
"$py" -u -m http.server 0 --bind 127.0.0.1 --directory "$tmp/www" >>"$tmp/server.log" 2>&1 &
server=$!
port=""
for _ in $(seq 1 50); do
  port="$(sed -n 's/.* port \([0-9][0-9]*\) .*/\1/p' "$tmp/server.log" | head -1)"
  [ -n "$port" ] && break
  sleep 0.2
done
[ -n "$port" ] || { cat "$tmp/server.log" >&2; echo "launch-smoke: the HTTP server did not start" >&2; exit 2; }

# simulator: the udid of an available iPhone simulator of the newest iOS runtime.
simulator() {
  xcrun simctl list -j devices available | "$py" -c '
import json, sys
devices = json.load(sys.stdin)["devices"]
for runtime in sorted(devices, reverse=True):
    if ".iOS-" in runtime:
        for device in devices[runtime]:
            if device["name"].startswith("iPhone"):
                sys.exit(print(device["udid"]))
sys.exit("launch-smoke: no available iPhone simulator")'
}

host=127.0.0.1
mode=--profile
device="$platform"
runner=()
case "$platform" in
  android) host=10.0.2.2 device="${SFM_ANDROID_DEVICE:-emulator-5554}" ;; # 10.0.2.2 is the host seen from the emulator
  ios)
    mode=--debug
    device="$(simulator)"
    xcrun simctl boot "$device" >/dev/null 2>&1 || true # already booted is fine
    ;;
  # A virtual display, and a session bus of its own: libsecret and notifications talk over D-Bus.
  linux) runner=(dbus-run-session -- xvfb-run -a) ;;
esac

(cd "$apps/$platform" && ${runner[@]+"${runner[@]}"} flutter drive "$mode" \
  --driver=test_driver/integration_test.dart --target=integration_test/launch_test.dart -d "$device" \
  --dart-define=SFM_SMOKE_URL="http://$host:$port/smoke.bin" --dart-define=SFM_SMOKE_SIZE="$size")
echo "launch-smoke: $platform passed"
