# Apps

The Flutter apps of SFM for Android, iOS, macOS, Windows and Linux. One user interface, shared by
every platform: the platform projects only hold what is specific to their system.

## Layout

A Dart workspace (`apps/pubspec.yaml`) with these members:

| Package | Role |
|---|---|
| `shared/sfm_api` | Typed client of the SFM API (generated from `api/openapi.yaml`), the tus client for resumable uploads, the server-sent events client, and `SfmFakeServer` for tests. Pure Dart. |
| `shared/sfm_core` | Domain models (`Sfm*`), repositories, session, local cache, transfer manager, and the `PlatformServices` interface (incoming shares, background transfers, open with, notifications). |
| `shared/sfm_ui` | Design system: tokens, light and dark themes, components and adaptive layouts. It has no text of its own. |
| `shared/sfm_app` | Screens, routes, translations and `runSfm(PlatformServices)`. |
| `android/` (and later `ios/`, `macos/`, `windows/`, `linux/`) | One thin project per platform: its entry point, its `PlatformServices` and its native folder. |

## Prerequisites

- Flutter at the version pinned in `apps/.fvmrc` (`make apps-bootstrap` checks it). Install it from
  the official releases, or with fvm, which reads that file.
- Java 17, to generate the API client with openapi-generator.
- The Android SDK and an emulator, for the integration test.

## Make targets

Run them from the repository root.

| Target | What it does |
|---|---|
| `make apps-bootstrap` | Checks the Flutter version, then `flutter pub get` in the workspace. |
| `make apps-analyze` | `dart format` leaves nothing to change, and `flutter analyze` finds no issue. |
| `make apps-test` | `dart test` in `sfm_api`, `flutter test` (without the reference-image tests) in the others. |
| `make apps-generate` | Regenerates the code generated from the contract (openapi-generator 7.27.0, downloaded once into `apps/.tools/`, then build_runner). Fix generated code through the generator's inputs (`apps/tool/openapi-generate.sh` and `apps/tool/openapi-templates/`), never by hand. |
| `make apps-check-generated` | Runs `apps-generate` and fails when the generated code differs from what is committed. |
| `make apps-reference-images` | Writes the reference images (real fonts, both themes, the screens in Portuguese): `shared/sfm_ui/test/reference/*.png` and `shared/sfm_app/test/reference/*.png`. They are what the visual identity is judged on; `apps-test` never compares them (tag `reference`), since font rendering differs between systems. Run it again after a visual change and look at the images before committing them. |
| `make apps-build-android` | Builds the Android release APK (signed with the debug key, as the template does) into `apps/android/build/app/outputs/flutter-apk/app-release.apk`. |
| `make apps-integration-android` | Runs the two flows of `apps/android/integration_test/` on `$(ANDROID_DEVICE)` (default `emulator-5554`), over plain HTTP against the fake server. `app_flow_test.dart`: first run, connect, set up, upload, preview, rename, favorite, trash, restore and sign out. `ai_flow_test.dart`: search from home to a passage opened at its page, a voice note transcribed by event and corrected, and Ask with a citation that opens its page. |

## Android

`apps/android` holds only the entry point (`lib/main.dart`), the platform services
(`lib/android_platform_services.dart`) and the native project; the screens come from
`shared/sfm_app`. Run the app with `flutter run` from `apps/android`, and the design system's
gallery with `flutter run -t lib/gallery_main.dart`.

The integration test needs an emulator. On a Mac with Apple Silicon, with the Android SDK's
command-line tools installed:

```bash
"$ANDROID_HOME/cmdline-tools/latest/bin/sdkmanager" "system-images;android-34;google_apis;arm64-v8a" "emulator"
"$ANDROID_HOME/cmdline-tools/latest/bin/avdmanager" create avd -n sfm34 -k "system-images;android-34;google_apis;arm64-v8a"
"$ANDROID_HOME/emulator/emulator" -avd sfm34 -no-window -no-audio &
adb wait-for-device && make apps-integration-android
```

CI uses the `x86_64` image of the same release.

## AI features

The AI screens show only what the server announces in the `features` of `GET /v1/server-info`:

| Feature | What appears with it |
|---|---|
| `ai` | Where the AI runs (a badge beside the connection state; it opens a sheet with each function), and for admins the AI administration: the setup assistant, functions, connections, models, and usage and budgets. |
| `ingestion` | The Insights tab of a file (title, summary, type and category, each correctable; entities, dates and amounts; the tags, the AI's marked as such) and its Notes tab (typed notes and one-tap voice notes, with their waveform and editable transcript); category and note badges on files; the categories in the administration. |
| `search` | Search from the home field: the search screen with inferred filters as chips and passages that open the file at their page or minute; similar files in Insights; the search index in the administration. |
| `ask` | Ask: an answer streamed from your files, with numbered citations that open each source where it is. |

The pipeline badge of a file and the queue in the administration need no feature. Without
`search`, the home field explains that search is not available.

Voice notes ask for the microphone through `PlatformServices.ensureMicrophonePermission()`; the
native permission requests of each platform come with the platform plans (P10). On Linux,
recording uses the system's `parecord`, `pactl` and `ffmpeg` (the `pulseaudio-utils` and `ffmpeg`
packages on Debian and Ubuntu).

The reference images of the AI screens, written by `make apps-reference-images` into
`shared/sfm_app/test/reference/`, in Portuguese over the sample collection of the spec's mockups
(§14.3):

- `ai_home_phone_light.png`: home on a phone, with where the AI runs and the files' badges.
- `ai_search_phone_light.png`: search results with an inferred date filter and their passages.
- `ai_file_insights_desktop_light.png`: the Insights tab of a lease.
- `ai_file_notes_desktop_dark.png`: its Notes tab, with a typed note and a 42 s voice note.
- `ai_setup_desktop_light.png`: the setup assistant, the local reference recipe tested at step 3.
- `ai_ask_phone_dark.png`: an answer with two citations, and its sources.

## Platform projects

`android/`, `ios/`, `macos/`, `windows/` and `linux/` hold only `main.dart`, the platform's
`PlatformServices`, the native project and its configuration. What the five share lives in
`shared/sfm_platform`, which has no screens. Packages and signing: `docs/apps/distribution.md`.

## CI

The `apps` workflow runs on changes to `apps/`, `api/`, the `Makefile` or itself: `check`
(bootstrap, generated code, analysis, tests; on failure the golden test failures are kept as an
artifact), `android` (the release APK) and `android-integration` (the flow tests on an API 34
`x86_64` emulator). The repository's `smoke` job installs Flutter too, since the smoke's last two
steps run the Dart API client against the stack (`shared/sfm_api/tool/api_smoke.dart`, then
`shared/sfm_api/tool/ai_smoke.dart` for the AI features).
