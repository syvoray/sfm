#!/usr/bin/env python3
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
"""Writes a PNG that shows DIGITS in large black type on white, for the vision check.

Usage: make-test-image.py DIGITS OUT.png
Standard library only, so it runs wherever python3 does.
"""
import struct
import sys
import zlib

# 5x7 bitmap glyphs, one string per row, "#" is ink.
GLYPHS = {
    "0": [" ### ", "#   #", "#  ##", "# # #", "##  #", "#   #", " ### "],
    "1": ["  #  ", " ##  ", "  #  ", "  #  ", "  #  ", "  #  ", " ### "],
    "2": [" ### ", "#   #", "    #", "   # ", "  #  ", " #   ", "#####"],
    "3": ["#####", "   # ", "  #  ", "   # ", "    #", "#   #", " ### "],
    "4": ["   # ", "  ## ", " # # ", "#  # ", "#####", "   # ", "   # "],
    "5": ["#####", "#    ", "#### ", "    #", "    #", "#   #", " ### "],
    "6": ["  ## ", " #   ", "#    ", "#### ", "#   #", "#   #", " ### "],
    "7": ["#####", "    #", "   # ", "  #  ", " #   ", " #   ", " #   "],
    "8": [" ### ", "#   #", "#   #", " ### ", "#   #", "#   #", " ### "],
    "9": [" ### ", "#   #", "#   #", " ####", "    #", "   # ", " ##  "],
}
SCALE = 12  # pixels per glyph cell
MARGIN = 4  # cells around the text


def render(digits: str) -> bytes:
    cols = len(digits) * 6 - 1 + 2 * MARGIN
    rows = 7 + 2 * MARGIN
    width, height = cols * SCALE, rows * SCALE
    raw = bytearray()
    for y in range(height):
        cy = y // SCALE - MARGIN
        raw.append(0)  # filter type: none
        for x in range(width):
            cx = x // SCALE - MARGIN
            ink = False
            if 0 <= cy < 7 and cx >= 0 and cx % 6 < 5 and cx // 6 < len(digits):
                ink = GLYPHS[digits[cx // 6]][cy][cx % 6] == "#"
            raw.append(0 if ink else 255)

    def chunk(kind: bytes, data: bytes) -> bytes:
        return struct.pack(">I", len(data)) + kind + data + struct.pack(">I", zlib.crc32(kind + data))

    ihdr = struct.pack(">IIBBBBB", width, height, 8, 0, 0, 0, 0)  # 8-bit greyscale
    return b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", ihdr) + chunk(b"IDAT", zlib.compress(bytes(raw), 9)) + chunk(b"IEND", b"")


def main(argv: list) -> int:
    if len(argv) != 3 or not argv[1].isdigit():
        print("usage: make-test-image.py DIGITS OUT.png", file=sys.stderr)
        return 2
    with open(argv[2], "wb") as out:
        out.write(render(argv[1]))
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
