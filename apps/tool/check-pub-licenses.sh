#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# check-pub-licenses.sh <pubspec.lock> [overrides-file]
#
# Every hosted package of the lock must carry only licenses of the allowed list, as the license:
# tags of https://pub.dev/api/packages/<name>/versions/<version>/score name them for the locked
# version. (The API help documents only /api/packages/<name>/score, which describes the latest
# release and has no tags until pub.dev has analyzed it; should the versioned endpoint change,
# the check fails instead of passing.) A line "<package> <SPDX id>" of the overrides file stands
# in for the registry's tags. Prints "licenses ok: <n> hosted packages" and
# exits 0; otherwise "not allowed: <name> <version>: <license>" (or ": no license detected") on
# stderr for each violation, and exits 1; exits 2 when the lock has no hosted package.
# SFM_LICENSE_CACHE=<dir> reads <name>.json files there instead of the network.
set -euo pipefail

lock=${1:?usage: check-pub-licenses.sh <pubspec.lock> [overrides-file]}
overrides=${2:-}
allowed=' apache-2.0 mit bsd-2-clause bsd-3-clause isc zlib mpl-2.0 '

hosted_packages() { # prints "<name> <version>" for every package whose source is "hosted"
  awk '
    /^  [A-Za-z0-9_]+:$/ { name = $1; sub(":", "", name); source = ""; next }
    /^    source: /      { source = $2 }
    /^    version: /     { version = $2; gsub("\"", "", version); if (source == "hosted") print name, version }
  ' "$lock"
}

score_of() { # prints the score JSON of version $2 of package $1
  if [ -n "${SFM_LICENSE_CACHE:-}" ]; then
    cat "$SFM_LICENSE_CACHE/$1.json"
  else
    curl -fsS --retry 3 "https://pub.dev/api/packages/$1/versions/$2/score"
  fi
}

override_of() { # prints the SPDX id the overrides file gives package $1, if any
  if [ -n "$overrides" ]; then
    awk -v package="$1" '!/^#/ && $1 == package { print $2; exit }' "$overrides"
  fi
}

licenses_in() { # the license tags of a score JSON on stdin, lower case, one per line
  # fsf-libre and osi-approved describe a license instead of naming it.
  { grep -o '"license:[^"]*"' || true; } |
    sed -e 's/^"license://' -e 's/"$//' |
    tr '[:upper:]' '[:lower:]' |
    { grep -v -x -e 'fsf-libre' -e 'osi-approved' || true; }
}

count=0
bad=0
while read -r name version; do
  count=$((count + 1))
  override=$(override_of "$name")
  if [ -n "$override" ]; then
    licenses=$(printf '%s\n' "$override" | tr '[:upper:]' '[:lower:]')
  else
    licenses=$(score_of "$name" "$version" | licenses_in)
  fi
  if [ -z "$licenses" ]; then
    echo "not allowed: $name $version: no license detected" >&2
    bad=1
    continue
  fi
  while read -r license; do
    case "$allowed" in
      *" $license "*) ;;
      *)
        echo "not allowed: $name $version: $license" >&2
        bad=1
        ;;
    esac
  done <<<"$licenses"
done < <(hosted_packages)

if [ "$count" -eq 0 ]; then
  echo "no hosted package in $lock" >&2
  exit 2
fi
if [ "$bad" -ne 0 ]; then
  exit 1
fi
echo "licenses ok: $count hosted packages"
