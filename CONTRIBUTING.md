# Contributing to Syvoray File Master

Thank you for helping. This guide covers what a change needs before it can be merged.

## Prerequisites

- Go 1.27
- Docker with Compose v2 or later
- GNU Make
- For the apps (`apps/`), which `make ci` now builds and tests too: Flutter at the version in
  `apps/.fvmrc`, Java 17, and the Android SDK with its command-line tools (the APK build; an
  emulator only for `make apps-integration-android`). `apps/README.md` has the details.
- Optional, to run every server test locally: `ffmpeg` and `poppler-utils` (`pdfinfo`, `pdftotext`,
  `pdftoppm`). The tests of the probe, `extract`, `notes` and `pipeline` need them, and without them
  are skipped with a message that says what to install; `SFM_TEST_REQUIRE_TOOLS=1`, as in CI, turns a
  missing program into a failure.
- Optional: `SFM_TEST_TIKA_URL=http://127.0.0.1:<port>` runs `TestTikaLive` against a local
  `apache/tika:4.2.0-2` (`docker run --rm -p 127.0.0.1:9998:9998 apache/tika:4.2.0-2`); without it
  the test is skipped. The other tests talk to a fake Tika.

## Language

Code, identifiers, comments, commit messages, documentation and the API are written in English.

## Commits

- Use [Conventional Commits](https://www.conventionalcommits.org/) (`feat:`, `fix:`, `docs:`, `chore:`, ...).
- Sign off every commit with `git commit -s`. The sign-off certifies the
  [Developer Certificate of Origin](https://developercertificate.org/); there is no CLA.

## License headers

Every source file starts with this header, using the comment syntax of its language
(right after the shebang in scripts):

```
// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
```

`make check-headers` reports any tracked file that lacks it.

## Generated code

Generated code is committed and never edited by hand. Change its source (for example
`api/openapi.yaml`) and regenerate.

## Dependencies

New dependencies must be licensed under one of: Apache-2.0, MIT, BSD-2-Clause, BSD-3-Clause,
ISC, Zlib or MPL-2.0. Nothing licensed under the GPL or AGPL may be linked into the code.

## Make targets

| Target | What it does |
|---|---|
| `make check-headers` | Tests the header checker, then checks every tracked source file for the SPDX header. |
| `make infra-test` | Tests the development and production scripts and renders the Compose models. It needs the Compose client, jq, and OpenSSL. |
| `make caddy-test` | Validates the three proxy modes in the pinned Caddy image. Requires Docker. |
| `make smoke-prod` | Runs the production stack, uploads files, then backs up and restores into a fresh project. Requires Docker. |
| `make server-generate` | Regenerates the server code from `api/openapi.yaml` and the SQL queries. |
| `make server-check-generated` | Regenerates and fails when the generated code was out of date. |
| `make server-lint` | Runs `go vet` and golangci-lint on the server. |
| `make server-license-check` | Fails when a dependency compiled into the server has a license outside the allowed list. |
| `make server-test` | Runs the server tests with the race detector (needs Docker for the PostgreSQL tests). |
| `make server-build` | Builds `server/bin/sfm` with the version and commit stamped in. |
| `make compose-config` | Validates the development and production Compose files. |
| `make models-test` | The local AI kit's tests, with stubs instead of hosts, GPUs and network. |
| `make models-compose-config` | Renders every recipe of the local AI kit for every GPU variant. |
| `make models-shellcheck` | ShellCheck at warning level on the kit's scripts; without a local `shellcheck`, run it as `make models-shellcheck SHELLCHECK="docker run --rm -v $PWD:/mnt -w /mnt koalaman/shellcheck:v0.11.0"`. |
| `make actionlint` | Lints the GitHub Actions workflows. |
| `make shellcheck` | Lints the shell scripts; it runs in CI and locally only when shellcheck is installed. |
| `make dev-up` / `make dev-down` | Starts and stops the development stack. |
| `make smoke` | Runs the development and production smoke tests in isolated Compose projects. |
| `make eval` | Scores the AI classification against a live model (see "AI quality"); never part of `make ci`. |
| `make apps-bootstrap` | Checks the Flutter version in `apps/.fvmrc`, then `flutter pub get` in the apps' workspace. |
| `make apps-check-generated` | Regenerates the apps' generated code (API client, database, translations) and fails when it was out of date. |
| `make apps-analyze` / `make apps-test` | `dart format` and `flutter analyze` on the apps; their tests, without the reference images. |
| `make apps-build-android` | Builds the Android release APK. |
| `make apps-integration-android` | The Android flow test on an emulator (see `apps/README.md`); not part of `make ci`. |
| `make apps-reference-images` | Writes the apps' reference images with real fonts; never compared, never part of `make ci`. |
| `make ci` | Runs the local gate: everything above except `shellcheck`, `server-build`, `dev-up`, `dev-down`, `apps-integration-android` and `apps-reference-images`. |

Host files and inventories under `infra/models/hosts/` stay out of git, and the kit reaches hosts by SSH key only: never add a password anywhere.

A release starts with the notes in [docs/releases/README.md](docs/releases/README.md).

## AI layer

- `make dev-up-fakeai` (and the smoke test) add `infra/compose/docker-compose.fakeai.yml` to the
  development stack: it runs `sfm fakeai`, a deterministic fake provider, and binds every AI role to it
  through `infra/compose/ai-bootstrap.dev.yaml` (format: `docs/ai/bootstrap.md`). `make dev-up` leaves
  AI unconfigured: use it with real files, whose analyses the fake would make up.
- Tests never call a real model. To run the capability tests against a real provider, set
  `SFM_LIVE_PRESET` and the `SFM_LIVE_*` variables listed in `server/internal/ai/live_test.go`, then run
  `make server-test-live`. Never run it in public CI.
- A provider that speaks one of the supported protocols is a YAML file in
  `server/internal/ai/catalog/presets/`; a known model is an entry in `server/internal/ai/catalog/models/`.
  Neither needs Go code.

## AI quality

`server/internal/evalset` is a versioned set of 15 sample files, at least one per taxonomy category,
each with the category it should get. It measures the classification of the analyze stage whenever
the prompt, the model or the provider changes (spec §18): it builds exactly the request the pipeline
sends and scores the replies.

- `SFM_EVAL_BASE_URL`: an OpenAI-compatible endpoint, ending in `/v1`. Without it the test is skipped.
- `SFM_EVAL_MODEL`: the model name the endpoint serves.
- `SFM_EVAL_API_KEY`: sent as a bearer token when set.
- `SFM_EVAL_RESPONSE_FORMAT`: `json_schema` (the default), `json_object` or `none`, for endpoints
  without structured output.
- `SFM_EVAL_MIN_ACCURACY`: optional; the run fails below it (for example `0.8`).

```bash
SFM_EVAL_BASE_URL=http://127.0.0.1:8000/v1 SFM_EVAL_MODEL=qwen3.8-27b make eval
```

A run costs 15 chat calls and never runs in CI. A new case is a file under
`server/internal/evalset/files/` and a line in `server/internal/evalset/cases.json`; write made-up
content, never real personal data.

## Apps on every platform

- `make apps-platform-test`: Dart tests of `apps/shared/sfm_platform` and of the five platform projects.
- `make apps-native-test`: the native tests this machine can run; it names the ones it skips. The iOS
  and macOS project tests need `gem install --user-install --no-document xcodeproj -v 1.28.1`; the Swift
  tests need `swiftc` (Xcode or its Command Line Tools); the Windows runner tests need Visual Studio 2022
  and CMake; the Linux runner tests need `cmake` and `libgtk-3-dev`.
- `make apps-tool-test`: tests of the packaging and release scripts.
- `make apps-smoke PLATFORM=<platform>`: starts the app on a device of that platform and downloads a
  file from a plain-HTTP server on this machine.
- Packages and signing: `docs/apps/distribution.md`.

## Before opening a pull request

Run `make ci` and make sure it passes.
