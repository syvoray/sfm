#!/bin/sh
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# The part of fetch.sh that runs where the files land (this machine or a GPU host). fetch.sh
# sends it to `sh -s -- DEST BASE_URL`, followed by `fetch_all` with a manifest of
# "SIZE<TAB>SHA256-or-dash<TAB>ID<TAB>PATH" lines as a here-document. POSIX sh only.
# ID names the content of a file (its SHA-256, or its git object id). DEST/.sfm-fetch keeps the ID
# every file was verified for, so a file counts as present only when both its size and its ID
# match: a new revision that keeps a file's size still replaces it.
set -u
dest="$1"
base="$2"
stamps="$dest/.sfm-fetch"

say() { printf 'fetch: %s\n' "$*"; }
size_of() { if [ -f "$1" ]; then wc -c <"$1" | tr -d ' '; else echo 0; fi; }
sha_of() {
  if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | cut -c1-64; else shasum -a 256 "$1" | cut -c1-64; fi
}
# stamp_of NAME: the ID recorded for DEST/NAME, or nothing.
stamp_of() { cat "$stamps/$1.id" 2>/dev/null; }
# present PATH SIZE ID: DEST/PATH is complete and was verified for ID.
present() { [ "$(size_of "$dest/$1")" -eq "$2" ] && [ "$(stamp_of "$1")" = "$3" ]; }
# resumable PATH SHA ID: DEST/PATH.part may be continued: it was started for ID, or it has no
# record and the SHA-256 check will catch a part of another revision.
resumable() { [ "$(stamp_of "$1.part")" = "$3" ] || { [ "$2" != - ] && [ ! -e "$stamps/$1.part.id" ]; }; }

fetch_all() {
  manifest="$(cat)"
  tab="$(printf '\t')"
  mkdir -p "$dest" || { say "cannot create $dest"; exit 1; }
  command -v curl >/dev/null 2>&1 || { say "curl is missing on this machine; install it and run the same command again"; exit 1; }

  # Bytes still missing: present files count nothing, partial ones count what is left.
  missing=0
  verify=no
  while IFS="$tab" read -r size sha id path; do
    [ -n "$path" ] || continue
    present "$path" "$size" "$id" && continue
    part=0
    if resumable "$path" "$sha" "$id"; then part="$(size_of "$dest/$path.part")"; fi
    missing=$((missing + size - part))
    [ "$sha" = - ] || verify=yes
  done <<MANIFEST
$manifest
MANIFEST
  if [ "$verify" = yes ] && ! command -v sha256sum >/dev/null 2>&1 && ! command -v shasum >/dev/null 2>&1; then
    say "neither sha256sum nor shasum is installed on this machine, so no download could be verified; install one and run the same command again"
    exit 1
  fi
  free=$(($(df -Pk "$dest" | awk 'NR == 2 { print $4 }') * 1024))
  margin=1073741824
  if [ "$missing" -gt 0 ] && [ $((missing + margin)) -gt "$free" ]; then
    say "not enough disk space in $dest: $(((missing + margin) / 1073741824)) GiB needed (1 GiB margin included), $((free / 1073741824)) GiB free"
    exit 5
  fi

  while IFS="$tab" read -r size sha id path; do
    [ -n "$path" ] || continue
    file="$dest/$path"
    if present "$path" "$size" "$id"; then
      say "present $path"
      continue
    fi
    mkdir -p "$(dirname "$file")" "$(dirname "$stamps/$path")" || { say "cannot create the directory of $path in $dest"; exit 1; }
    if ! resumable "$path" "$sha" "$id"; then rm -f "$file.part"; fi
    printf '%s\n' "$id" >"$stamps/$path.part.id"
    if [ "$(size_of "$file.part")" -lt "$size" ]; then
      status="$(curl -q -fsSL --proto '=https' --proto-redir '=https' --retry 5 --retry-delay 10 -w '%{http_code}' \
        -C - -o "$file.part" "$base/$path")"
      rc=$?
      if [ "$rc" -ne 0 ]; then
        case "$status" in
          401 | 403 | 404 | 410) say "$path: HTTP $status from $base/$path; running again will not help" ;;
          *) say "download of $path stopped (curl exit $rc); run the same command again to resume" ;;
        esac
        exit 1
      fi
    fi
    got="$(size_of "$file.part")"
    if [ "$got" -ne "$size" ]; then
      rm -f "$file.part" "$stamps/$path.part.id"
      say "size mismatch for $path: $got bytes, expected $size"
      exit 1
    fi
    if [ "$sha" != "-" ] && [ "$(sha_of "$file.part")" != "$sha" ]; then
      rm -f "$file.part" "$stamps/$path.part.id"
      say "checksum mismatch for $path"
      exit 1
    fi
    mv "$file.part" "$file"
    printf '%s\n' "$id" >"$stamps/$path.id"
    rm -f "$stamps/$path.part.id"
    say "ok $path"
  done <<MANIFEST
$manifest
MANIFEST
  say "done: $dest"
}
