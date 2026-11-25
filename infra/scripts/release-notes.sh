#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
set -euo pipefail
# shellcheck source=lib.sh
. "$(dirname "$0")/lib.sh"

usage() {
  echo "Usage: release-notes.sh --check VERSION" >&2
  echo "       release-notes.sh VERSION IMAGE DIGEST" >&2
  exit 2
}

if [ "${1:-}" = --check ]; then
  [ "$#" -eq 2 ] || usage
  version="$2"
else
  [ "$#" -eq 3 ] || usage
  version="$1"
fi

# The server and apps publish on the same tag. Keep their version limits in one place.
if [ "$version" != "${version#v}" ] ||
  ! bash "$SFM_ROOT/apps/tool/version.sh" "$version" >/dev/null 2>&1; then
  die "'$version' is not a release number such as 1.2.3 (tags are v1.2.3)"
fi

notes_path="docs/releases/$version.md"
notes="${SFM_RELEASES_DIR:-$SFM_ROOT/docs/releases}/$version.md"
[ -f "$notes" ] || die "$notes_path is missing. Fix: write the release notes" \
  "(docs/releases/README.md), merge them, then tag again"
count="$(grep -c '^Reindex required:' "$notes" || true)"
[ "$count" = 1 ] || die "$notes_path must have exactly one 'Reindex required:' line (found $count)"
grep -Eq '^Reindex required: (yes|no)$' "$notes" ||
  die "$notes_path: write 'Reindex required: yes' or 'Reindex required: no'"

if [ "$1" = --check ]; then exit 0; fi

cat "$notes"
cat <<EOF

## Server image

\`\`\`
docker pull $2:$version
\`\`\`

Platforms: linux/amd64, linux/arm64. Digest: \`$3\`

## Upgrading

EOF
printf '%s %s\n' \
  "Follow docs/hosting/upgrade.md: check out tag v$version, then run" \
  "\`infra/scripts/upgrade.sh $version\`."
