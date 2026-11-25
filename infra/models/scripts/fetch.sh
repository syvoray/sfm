#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Downloads the files of a public Hugging Face repository at one commit into DEST, on this
# machine or, with --ssh, on a GPU host. The listing and every check run here; only
# fetch-files.sh and the manifest go to the host. Anonymous: no token is ever read or sent.
# Usage: fetch.sh [--ssh TARGET] [--revision REV] [--include GLOB]... [--dry-run] REPO DEST
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
# shellcheck source=infra/models/scripts/lib.sh
. "$here/lib.sh"

usage='usage: fetch.sh [--ssh TARGET] [--revision REV] [--include GLOB]... [--dry-run] REPO DEST'
target="" revision=main dry_run=""
includes=()
positional=()
while [ "$#" -gt 0 ]; do
  case "$1" in
    --ssh)
      [ "$#" -ge 2 ] || die 2 "$usage"
      target="$2"
      shift 2
      ;;
    --revision)
      [ "$#" -ge 2 ] || die 2 "$usage"
      revision="$2"
      shift 2
      ;;
    --include)
      [ "$#" -ge 2 ] || die 2 "$usage"
      includes+=("$2")
      shift 2
      ;;
    --dry-run)
      dry_run=--dry-run
      shift
      ;;
    -*) die 2 "$usage" ;;
    *)
      positional+=("$1")
      shift
      ;;
  esac
done
[ "${#positional[@]}" -eq 2 ] || die 2 "$usage"
repo="${positional[0]}"
dest="${positional[1]}"

[[ "$repo" =~ ^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$ ]] && [[ "$repo" != *..* ]] ||
  die 2 "REPO must be owner/name: $repo"
[[ "$revision" =~ ^[A-Za-z0-9._-]+$ ]] || die 2 "--revision may hold only letters, digits and . _ -: $revision"
case "$dest" in /*) ;; *) die 2 "DEST must be an absolute path: $dest" ;; esac
case "$dest" in *[!A-Za-z0-9_./-]*) die 2 "DEST may hold only letters, digits and _ . / -: $dest" ;; esac
case "$target" in -*) die 2 "--ssh takes user@host, not an option: $target" ;; esac
need curl jq
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

# matches PATH: true without --include, or when PATH matches one of the globs.
matches() {
  local pattern
  [ "${#includes[@]}" -gt 0 ] || return 0
  for pattern in "${includes[@]}"; do
    # shellcheck disable=SC2254 # the include patterns are globs on purpose
    case "$1" in $pattern) return 0 ;; esac
  done
  return 1
}

# Anonymous HTTPS only: no token, no Authorization header, no .netrc, no ~/.curlrc (-q).
hub() { curl -q -fsS --proto '=https' --max-time 60 "$@"; }

# Everything Hugging Face answers is checked before it is used: values that reach a shell, here
# (arithmetic) or on the host (the command line of ssh), must be exactly what they claim to be.
commit="$(hub "https://huggingface.co/api/models/$repo/revision/$revision" | jq -r '.sha // empty')" ||
  die 1 "$repo@$revision was not found; only public repositories can be fetched"
[ -n "$commit" ] || die 1 "$repo@$revision was not found"
[[ "$commit" =~ ^[0-9a-f]{40}$ ]] || die 1 "unexpected commit id for $repo@$revision: $commit"

listing="$(hub -D "$work/headers" "https://huggingface.co/api/models/$repo/tree/$commit?recursive=true")" ||
  die 1 "cannot list the files of $repo@$commit"
printf '%s' "$listing" | jq -e 'type == "array"' >/dev/null || die 1 "unexpected file listing for $repo@$commit"
if grep -qi '^link:.*rel="next"' "$work/headers" 2>/dev/null; then
  die 1 "$repo lists more files than one page holds; fetch.sh reads a single page, so it stops rather than fetch part of the repository"
fi
# The manifest: SIZE, SHA-256 (or - when the file is not in LFS), ID and PATH. ID names the
# content: the SHA-256 of an LFS file, the git object id of any other one (the commit when the
# listing gives none).
manifest="" count=0 total=0
while IFS=$'\t' read -r size sha id path; do
  [ -n "$path" ] || continue
  case "/$path/" in */../* | *[!A-Za-z0-9._/+-]*) die 1 "refusing an unsafe file name in $repo: $path" ;; esac
  [[ "$size" =~ ^[0-9]{1,15}$ ]] || die 1 "unexpected size for $path in $repo: $size"
  [[ "$sha" =~ ^([0-9a-f]{64}|-)$ ]] || die 1 "unexpected checksum for $path in $repo: $sha"
  [[ "$id" =~ ^[0-9a-f]{40,64}$ ]] || die 1 "unexpected object id for $path in $repo: $id"
  matches "$path" || continue
  manifest="$manifest$size"$'\t'"$sha"$'\t'"$id"$'\t'"$path"$'\n'
  count=$((count + 1))
  total=$((total + size))
done < <(printf '%s' "$listing" | jq -r --arg c "$commit" '.[] | select(.type == "file")
  | "\(.size)\t\(.lfs.oid // "-")\t\(.lfs.oid // .oid // $c)\t\(.path)"')
[ "$count" -gt 0 ] || die 2 "no file of $repo matches the --include patterns"

printf 'fetch: %s at commit %s: %s files, %s bytes, into %s%s\n' "$repo" "$commit" "$count" "$total" "$dest" "${target:+ on $target}"
if [ -n "$dry_run" ]; then
  printf '%s' "$manifest" | awk -F'\t' '{ printf "fetch: would get %s (%s bytes)\n", $4, $1 }'
  exit 0
fi

# fetch-files.sh runs where the files land; the manifest travels as a here-document.
script="$(cat "$here/fetch-files.sh")"$'\n'"fetch_all <<'SFM_MANIFEST'"$'\n'"$manifest""SFM_MANIFEST"
base="https://huggingface.co/$repo/resolve/$commit"
if [ -n "$target" ]; then
  ssh_check "$target"
  printf '%s\n' "$script" | ssh "${SFM_SSH_OPTS[@]}" "$target" sh -s -- "$dest" "$base"
else
  printf '%s\n' "$script" | sh -s -- "$dest" "$base"
fi
