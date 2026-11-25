#!/usr/bin/env bash
# SPDX-License-Identifier: Apache-2.0
# Copyright 2026 The Syvoray File Master Authors
#
# Generates the typed client of apps/shared/sfm_api from api/openapi.yaml: openapi-generator's
# dart-dio generator with json_serializable, then build_runner for the .g.dart files. The jar is
# downloaded once into apps/.tools/ and checked against the SHA-1 Maven Central publishes.
set -euo pipefail

root="$(cd "$(dirname "$0")/../.." && pwd)"
version=7.27.0
sha1=1c5eb64ca278d5b018342b15594353a6569fbc9a
tools="$root/apps/.tools"
jar="$tools/openapi-generator-cli-$version.jar"
url="https://repo1.maven.org/maven2/org/openapitools/openapi-generator-cli/$version/openapi-generator-cli-$version.jar"
pkg="$root/apps/shared/sfm_api"

mkdir -p "$tools"
if [ ! -f "$jar" ]; then
  curl -fsSL -o "$jar.part" "$url"
  mv "$jar.part" "$jar"
fi
if [ "$(shasum -a 1 "$jar" | cut -d ' ' -f 1)" != "$sha1" ]; then
  rm -f "$jar"
  echo "openapi-generator jar checksum mismatch" >&2
  exit 1
fi

out="$(mktemp -d)"
trap 'rm -rf "${out:?}"' EXIT
java -jar "$jar" generate \
  -i "$root/api/openapi.yaml" -g dart-dio -t "$root/apps/tool/openapi-templates" -o "$out" \
  --model-name-prefix Api \
  --additional-properties=pubName=sfm_api,sourceFolder=src/generated,serializationLibrary=json_serializable,skipCopyWith=true,enumUnknownDefaultCase=true,clientName=SfmApiClient \
  --reserved-words-mappings=source=source \
  --import-mappings=ApiCreateFileNoteRequest=package:sfm_api/src/generated/model/api_note_text.dart \
  --global-property=apiTests=false,modelTests=false,apiDocs=false,modelDocs=false >/dev/null

rm -rf "${pkg:?}/lib/src/generated"
mkdir -p "$pkg/lib/src"
cp -R "$out/lib/src/generated" "$pkg/lib/src/generated"
cp "$out/lib/sfm_api.dart" "$pkg/lib/src/generated/generated.dart"
dart format "$pkg/lib/src/generated/generated.dart" >/dev/null
(cd "$pkg" && dart run build_runner build)
