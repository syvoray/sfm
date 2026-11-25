// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_app/src/preview/preview_spec.dart';
import 'package:sfm_core/sfm_core.dart';

SfmFile named(String name, String mime) => SfmFile(
  id: 'f',
  spaceId: 's',
  parentId: 'p',
  name: name,
  path: '/$name',
  size: 1,
  mime: mime,
  sha256: 'x',
  versionId: 'v',
  versionNo: 1,
  createdAt: DateTime.utc(2026),
  updatedAt: DateTime.utc(2026),
  favorite: false,
  tags: const [],
  contentUrl: Uri.parse('http://nas.local/c'),
);

void main() {
  test('previews are chosen by type, then by name', () {
    const code = PreviewKind.code;
    final cases = <(String, String), PreviewSpec>{
      ('photo.jpg', 'image/jpeg'): const PreviewSpec(PreviewKind.image),
      ('logo.svg', 'image/svg+xml'): const PreviewSpec(code, language: 'xml'),
      ('contract.pdf', 'application/pdf'): const PreviewSpec(PreviewKind.pdf),
      ('call.m4a', 'audio/mp4'): const PreviewSpec(PreviewKind.audio),
      ('clip.mp4', 'video/mp4'): const PreviewSpec(PreviewKind.video),
      ('README.md', 'text/plain'): const PreviewSpec(PreviewKind.markdown),
      ('main.py', 'text/x-python'): const PreviewSpec(code, language: 'python'),
      ('app.dart', 'application/octet-stream'): const PreviewSpec(code, language: 'dart'),
      ('data.json', 'application/json'): const PreviewSpec(code, language: 'json'),
      ('feed', 'application/json; charset=utf-8'): const PreviewSpec(code, language: 'json'),
      ('Dockerfile', 'text/plain'): const PreviewSpec(code, language: 'dockerfile'),
      ('notes.txt', 'text/plain; charset=utf-8'): const PreviewSpec(PreviewKind.text),
      ('archive.zip', 'application/zip'): const PreviewSpec(PreviewKind.none),
      ('report.docx', 'application/vnd.openxmlformats-officedocument.wordprocessingml.document'):
          const PreviewSpec(PreviewKind.none),
    };
    cases.forEach(
      (input, expected) =>
          expect(previewSpecOf(named(input.$1, input.$2)), expected, reason: input.$1),
    );
  });
}
