#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Reports every tracked source file that lacks the SPDX license header.
# A file passes when one of its first 10 lines contains
# "SPDX-License-Identifier: Apache-2.0" or "Code generated".
#
# Usage: check-license-headers.sh [DIR]
# Exit status: 0 when every covered file has a header, 1 otherwise.
set -euo pipefail

dir="${1:-.}"
status=0

while IFS= read -r -d '' file; do
  case "$(basename "$file")" in
    *.go | *.dart | *.sh | *.sql | *.yaml | *.yml | Dockerfile | Dockerfile.* | Makefile | *.mk) ;;
    *) continue ;;
  esac
  # A tracked file deleted from the working tree has nothing to check.
  [ -f "$dir/$file" ] || continue
  top="$(head -n 10 "$dir/$file")"
  if ! grep -qE 'SPDX-License-Identifier: Apache-2\.0|Code generated' <<<"$top"; then
    echo "missing SPDX header: $file" >&2
    status=1
  fi
done < <(git -C "$dir" ls-files -z)

exit "$status"
