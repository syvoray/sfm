#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Regenerates the two capability-probe fixtures. They are committed; run this only to change them.
# Needs Docker. Usage: generate.sh [OUTPUT_DIR]   (default: the directory of this script)
set -euo pipefail

out="$(cd "${1:-$(dirname "$0")}" && pwd)"
docker run --rm -v "$out:/out" debian:trixie-slim sh -euc '
  apt-get update -qq
  apt-get install -y -qq --no-install-recommends ffmpeg fonts-dejavu-core >/dev/null
  ffmpeg -hide_banner -loglevel error -y -f lavfi \
    -i "color=c=white:s=640x240,drawtext=fontfile=/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf:text=48217:fontsize=140:fontcolor=black:x=(w-text_w)/2:y=(h-text_h)/2" \
    -frames:v 1 -q:v 3 -bitexact -map_metadata -1 /out/probe-number.jpg
  ffmpeg -hide_banner -loglevel error -y -f lavfi \
    -i "flite=text=The weather is sunny today and the train arrives at noon.:voice=slt" \
    -ac 1 -ar 16000 -c:a pcm_s16le -bitexact -map_metadata -1 /out/probe-speech.wav
  ffmpeg -version | head -n 1
'
