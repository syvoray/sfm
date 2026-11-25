// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_test/flutter_test.dart';
import 'package:open_file/open_file.dart';
import 'package:sfm_platform/sfm_platform.dart';

void main() {
  test('a done result opens quietly', () async {
    String? opened;
    await FileOpener(
      open: (path) async {
        opened = path;
        return OpenResult();
      },
    ).open('/data/a.pdf');
    expect(opened, '/data/a.pdf');
  });

  test('every failure becomes a stable code', () async {
    const codes = {
      ResultType.fileNotFound: 'file_not_found',
      ResultType.noAppToOpen: 'no_app',
      ResultType.permissionDenied: 'permission_denied',
      ResultType.error: 'open_failed',
    };
    for (final MapEntry(key: type, value: code) in codes.entries) {
      final opener = FileOpener(
        open: (_) async => OpenResult(type: type, message: 'x'),
      );
      await expectLater(
        opener.open('/data/a.pdf'),
        throwsA(isA<FileOpenException>().having((e) => e.code, 'code', code)),
        reason: '$type',
      );
    }
  });
}
