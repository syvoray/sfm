#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Packs the Linux bundle into sfm-<version>-x86_64.AppImage with appimagetool and the type 2
# runtime, both pinned by SHA-256. AppImages are not signed here; the release lists the SHA-256
# of every file. Usage: package-appimage.sh <bundle-dir> <version> <out-dir>
set -euo pipefail

usage="usage: package-appimage.sh <bundle-dir> <version> <out-dir>"
bundle="${1:?$usage}"
version="${2:?$usage}"
out="${3:?$usage}"
tool="$(cd "$(dirname "$0")" && pwd)"
packaging="${SFM_LINUX_PACKAGING:-$tool/../linux/linux/packaging}"
cache="${SFM_TOOL_CACHE:-${XDG_CACHE_HOME:-$HOME/.cache}/sfm-tools}"

# Upstream publishes only rolling "continuous" builds. When one is replaced the check below
# fails: review the new build, then update the digest here.
APPIMAGETOOL_URL=https://github.com/AppImage/appimagetool/releases/download/continuous/appimagetool-x86_64.AppImage
APPIMAGETOOL_SHA256=e8c1169c4af66c3184d7ee110713d4be04befe671fa358e2c1591ee840553b03
RUNTIME_URL=https://github.com/AppImage/type2-runtime/releases/download/continuous/runtime-x86_64
RUNTIME_SHA256=617aa77314d57c8b8e4fae9c3f0b35af7b30d5529cb69e98f64f92510ed98a46

[ -x "$bundle/sfm" ] || { echo "package-appimage: no sfm executable in $bundle" >&2; exit 2; }
[ "$(uname -s)-$(uname -m)" = Linux-x86_64 ] || { echo "package-appimage: runs on Linux x86_64 only" >&2; exit 2; }

# fetch <url> <sha256> <name>: downloads once into the cache and checks the digest every time.
fetch() {
  local file="$cache/$3"
  mkdir -p "$cache"
  if [ ! -f "$file" ]; then
    curl -fsSL --retry 3 -o "$file.part" "$1"
    mv "$file.part" "$file"
  fi
  if [ "$(sha256sum "$file" | cut -d' ' -f1)" != "$2" ]; then
    rm -f "$file"
    echo "package-appimage: $3 changed upstream ($1); review the new build and update its SHA-256 in apps/tool/package-appimage.sh" >&2
    exit 2
  fi
  chmod +x "$file"
}
fetch "$APPIMAGETOOL_URL" "$APPIMAGETOOL_SHA256" appimagetool-x86_64.AppImage
fetch "$RUNTIME_URL" "$RUNTIME_SHA256" runtime-x86_64

work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT
appdir="$work/SFM.AppDir"
mkdir -p "$appdir/usr/lib/sfm" "$appdir/usr/share/applications" "$appdir/usr/share/metainfo" \
  "$appdir/usr/share/icons/hicolor/512x512/apps"
cp -R "$bundle/." "$appdir/usr/lib/sfm/"
cp "$packaging/com.syvoray.sfm.desktop" "$appdir/"
cp "$packaging/com.syvoray.sfm.desktop" "$appdir/usr/share/applications/"
cp "$packaging/com.syvoray.sfm.png" "$appdir/"
cp "$packaging/com.syvoray.sfm.png" "$appdir/usr/share/icons/hicolor/512x512/apps/"
cp "$packaging/com.syvoray.sfm.metainfo.xml" "$appdir/usr/share/metainfo/"
ln -s com.syvoray.sfm.png "$appdir/.DirIcon"
cat >"$appdir/AppRun" <<'EOF'
#!/bin/sh
here="$(dirname "$(readlink -f "$0")")"
exec "$here/usr/lib/sfm/sfm" "$@"
EOF
chmod +x "$appdir/AppRun"

mkdir -p "$out"
image="$out/sfm-$version-x86_64.AppImage"
# The metadata is validated in its own step (Task 12); APPIMAGE_EXTRACT_AND_RUN avoids FUSE.
ARCH=x86_64 APPIMAGE_EXTRACT_AND_RUN=1 "$cache/appimagetool-x86_64.AppImage" --no-appstream \
  --runtime-file "$cache/runtime-x86_64" "$appdir" "$image" >"$work/appimagetool.log" 2>&1 \
  || { cat "$work/appimagetool.log" >&2; exit 1; }
echo "$image"
