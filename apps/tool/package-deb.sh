#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Packs the Linux bundle into sfm_<deb version>_amd64.deb. Debian packages are not signed here;
# the release lists the SHA-256 of every file. Usage: package-deb.sh <bundle-dir> <version> <out-dir>
set -euo pipefail

usage="usage: package-deb.sh <bundle-dir> <version> <out-dir>"
bundle="${1:?$usage}"
version="${2:?$usage}"
out="${3:?$usage}"
tool="$(cd "$(dirname "$0")" && pwd)"
packaging="${SFM_LINUX_PACKAGING:-$tool/../linux/linux/packaging}"
# Provisional until the project has a contact address (spec §21 item 7).
maintainer="${SFM_DEB_MAINTAINER:-The Syvoray File Master Authors <sfm@invalid>}"

[ -x "$bundle/sfm" ] || { echo "package-deb: no sfm executable in $bundle" >&2; exit 2; }
command -v dpkg-deb >/dev/null || { echo "package-deb: dpkg-deb not found (Debian or Ubuntu only)" >&2; exit 2; }
deb_version="$(bash "$tool/version.sh" "$version" | sed -n 's/^deb=//p')"

root="$(mktemp -d)"
trap 'rm -rf "$root"' EXIT
mkdir -p "$root/DEBIAN" "$root/usr/lib/sfm" "$root/usr/bin" "$root/usr/share/applications" \
  "$root/usr/share/icons/hicolor/512x512/apps" "$root/usr/share/metainfo" "$root/usr/share/doc/sfm"
cp -R "$bundle/." "$root/usr/lib/sfm/"
ln -s ../lib/sfm/sfm "$root/usr/bin/sfm"
cp "$packaging/com.syvoray.sfm.desktop" "$root/usr/share/applications/"
cp "$packaging/com.syvoray.sfm.png" "$root/usr/share/icons/hicolor/512x512/apps/"
cp "$packaging/com.syvoray.sfm.metainfo.xml" "$root/usr/share/metainfo/"
cat >"$root/usr/share/doc/sfm/copyright" <<'EOF'
Format: https://www.debian.org/doc/packaging-manuals/copyright-format/1.0/
Upstream-Name: SFM

Files: *
Copyright: 2026 The Syvoray File Master Authors
License: Apache-2.0
 On Debian systems the full text is in /usr/share/common-licenses/Apache-2.0.
EOF
cat >"$root/DEBIAN/control" <<EOF
Package: sfm
Version: $deb_version
Architecture: amd64
Maintainer: $maintainer
Installed-Size: $(du -sk "$root/usr" | cut -f1)
Depends: libgtk-3-0t64 | libgtk-3-0, libsecret-1-0, libgstreamer1.0-0, libgstreamer-plugins-base1.0-0, xdg-utils
Recommends: gstreamer1.0-plugins-good, pulseaudio-utils, ffmpeg
Section: utils
Priority: optional
Homepage: https://github.com/syvoray/sfm
Description: Self-hosted file manager that understands your files
 Desktop app for an SFM server: browse, send and receive files and folders.
 Audio previews play through GStreamer; voice notes record with parecord and
 pactl (pulseaudio-utils) and ffmpeg.
EOF
chmod -R u=rwX,go=rX "$root"

mkdir -p "$out"
deb="$out/sfm_${deb_version}_amd64.deb"
dpkg-deb --root-owner-group --build "$root" "$deb" >/dev/null
echo "$deb"
