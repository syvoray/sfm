<!-- SPDX-License-Identifier: Apache-2.0 -->
<!-- Copyright 2026 The Syvoray File Master Authors -->
# Distributing the SFM apps

A version tag (`v1.2.3`, `v1.2.3-rc.1`) starts two workflows. The server release workflow creates
the GitHub release of the tag and publishes the server image. The `apps-release` workflow builds the
app packages and attaches them to that release; it never creates a release. If the release does not
appear within 30 minutes, the `attach` job fails and says so: run the server release workflow for the
tag, then re-run the failed `attach` job.

Tags have the form `vX.Y.Z` or `vX.Y.Z-rc.N`, without leading zeros: major up to 209, minor up to
99, patch up to 999 and N from 1 to 98. The app stores accept a build only when its build number is
higher than the last one, so `apps/tool/version.sh` numbers each release candidate before its
release (`1.2.3-rc.1`, then `1.2.3-rc.2`, then `1.2.3`, then `1.2.4-rc.1`) and stops the app
release for any other form.

## What each tag produces

| Platform | Package | Signed when the secrets are set | Without the secrets |
|---|---|---|---|
| Android | `sfm-<v>-android.aab`, `sfm-<v>-android.apk` | upload key | debug key: the APK installs, Google Play refuses the AAB |
| iOS | `sfm-<v>-ios.ipa` | Apple Distribution, for App Store Connect | no package; the job only proves that the app compiles |
| macOS | `sfm-<v>-macos.dmg` | Developer ID, notarized when the notary key is set | ad hoc signature: macOS asks the user to allow the app in System Settings, Privacy & Security |
| Windows | `sfm-<v>-windows-x64.zip`, `sfm-<v>-windows-x64.msix` | code signing certificate (the MSIX) | the zip only; SmartScreen may warn before the first run |
| Linux | `sfm_<v>_amd64.deb`, `sfm-<v>-x86_64.AppImage` | not signed | the same |

Without the upload key, each build is signed with the debug key of the runner that made it. Android
installs an update only over an app with the same signature, so an unsigned APK of one release does
not update another: uninstall the app first, which deletes what it keeps on the device (the files on
the server stay).

A release candidate's MSIX has its release's version (`1.2.3.0` for `v1.2.3-rc.1`), and Windows
does not install a package over an installed one of the same version with other content: uninstall
the candidate before installing the release. Release candidates name the deb with Debian's tilde,
which orders them before the release: `sfm_1.2.3~rc.1_amd64.deb`.

The macOS app runs outside the App Sandbox, which Developer ID distribution does not require: the
upload of a file the user chose resumes after the app restarts, which a sandboxed app could do
only by keeping security-scoped bookmarks. The Mac App Store would need both.

`SHA256SUMS-apps.txt` on the release lists the SHA-256 of every app package. Check a download with
`sha256sum -c SHA256SUMS-apps.txt --ignore-missing`.

## Signing secrets

Set them in the repository settings, under Secrets and variables, Actions. Files are stored
base64-encoded (`base64 -i <file>` on macOS, `base64 -w0 <file>` on Linux). A platform signs only
when its first secret is set; if that one is set and a companion is missing, the job fails and names
the missing secret, before anything is built; with the notary key, its key id and issuer id are
companions too. No script prints a secret. Decoded files live in the runner's temporary directory
with mode 600 and disappear with the runner.

| Secret | Content |
|---|---|
| `SFM_ANDROID_KEYSTORE_BASE64` | the upload keystore (`.jks`) |
| `SFM_ANDROID_KEYSTORE_PASSWORD`, `SFM_ANDROID_KEY_ALIAS`, `SFM_ANDROID_KEY_PASSWORD` | its password, the key alias and the key password |
| `SFM_IOS_CERTIFICATE_P12_BASE64`, `SFM_IOS_CERTIFICATE_PASSWORD` | the Apple Distribution certificate with its private key (`.p12`) and its password |
| `SFM_IOS_PROFILE_BASE64`, `SFM_IOS_SHARE_PROFILE_BASE64` | App Store provisioning profiles for `com.syvoray.sfm` and `com.syvoray.sfm.ShareExtension`, both with the app group `group.com.syvoray.sfm`; their names may use only letters, digits, spaces, dots, dashes and underscores |
| `SFM_APPLE_TEAM_ID` | the ten-character Apple team id |
| `SFM_MACOS_CERTIFICATE_P12_BASE64`, `SFM_MACOS_CERTIFICATE_PASSWORD` | the Developer ID Application certificate with its private key (`.p12`) and its password |
| `SFM_MACOS_SIGN_IDENTITY` | the certificate's name, as in `Developer ID Application: <name> (<team id>)` |
| `SFM_APPLE_NOTARY_KEY_BASE64`, `SFM_APPLE_NOTARY_KEY_ID`, `SFM_APPLE_NOTARY_ISSUER_ID` | an App Store Connect API key (`.p8`), its key id and its issuer id, for notarization |
| `SFM_WINDOWS_CERTIFICATE_PFX_BASE64`, `SFM_WINDOWS_CERTIFICATE_PASSWORD` | a code signing certificate (`.pfx`) and its password |
| `SFM_WINDOWS_PUBLISHER` | the certificate subject, exactly, as in `CN=<name>, O=<organization>, C=<country>`; the MSIX publisher must match it |

## What needs a developer account

- Google Play: a Google Play Console account. Without it, people install the APK by hand.
- iOS: the Apple Developer Program, for any install on a device, TestFlight or the App Store. Without it there is no iOS package.
- macOS: the Apple Developer Program, for Developer ID and notarization. Without it, the DMG works after the user allows the app once.
- Windows: a code signing certificate from a trusted authority, for the MSIX. Without it, the zip runs from any folder.
- Linux: nothing.

## What Linux must provide

The app uses these from the system and does not ship them. The deb declares them; with the
AppImage, install them yourself (Debian and Ubuntu names):

- GTK 3, libsecret and GStreamer 1.0: `libgtk-3-0t64` (or `libgtk-3-0`), `libsecret-1-0`,
  `libgstreamer1.0-0` and `libgstreamer-plugins-base1.0-0`. Without them the app does not start.
- Opening a file with another app, and showing it in its folder when the file manager does not
  answer over D-Bus, use `xdg-open` (`xdg-utils`).
- Audio previews need the GStreamer good plugins (`gstreamer1.0-plugins-good`).
- Voice notes record with `parecord` and `pactl` (`pulseaudio-utils`, which also works on PipeWire)
  and encode with `ffmpeg`. Without them the app says why it cannot record.
- Videos do not play inside the app on Linux: every video player library available for Linux uses
  libmpv, distributed under the GPL, or a commercially licensed library, which the project's license
  rules exclude. The app shows the video's thumbnail and opens it with another app.

## Building a package on your machine

Run `bash apps/tool/package-<platform>.sh <version> dist` on the matching system (on Windows, in Git
Bash). Without the `SFM_*` variables the result is the unsigned package of the table above.

## The AppImage tools

`apps/tool/package-appimage.sh` downloads appimagetool and the type 2 runtime from the AppImage
project's `continuous` releases and checks their SHA-256. When the project replaces a build, packaging
stops with `changed upstream`: read what changed in the new build, then update `APPIMAGETOOL_SHA256` or
`RUNTIME_SHA256` in that script in a commit of its own. The same check runs in the Linux job of
every pull request, which fails the same way until that commit lands: the accepted cost of pinning
tools that upstream publishes only as rolling builds.
