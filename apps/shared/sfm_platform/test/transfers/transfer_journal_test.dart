// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_platform/sfm_platform.dart';

void main() {
  late Directory dir;
  late File file;

  setUp(() {
    dir = Directory.systemTemp.createTempSync('sfm-journal-');
    file = File('${dir.path}/nested/journal.json');
  });

  tearDown(() => dir.deleteSync(recursive: true));

  test('keeps entries across instances, as across processes', () async {
    final first = FileTransferJournal(() async => file);
    await first.write('u1', '{"a":1}');
    await first.write('u2', '{"b":2}');
    await first.remove('u1');
    expect(await FileTransferJournal(() async => file).read(), {'u2': '{"b":2}'});
    expect(File('${file.path}.tmp').existsSync(), isFalse, reason: 'written through a rename');
  });

  test('changes made at once all land, one after another', () async {
    final journal = FileTransferJournal(() async => file);
    await Future.wait([for (var i = 0; i < 20; i++) journal.write('u$i', '$i')]);
    expect(await journal.read(), hasLength(20));
  });

  test('a missing or damaged journal reads as empty and is replaced', () async {
    final journal = FileTransferJournal(() async => file);
    expect(await journal.read(), isEmpty);
    file
      ..createSync(recursive: true)
      ..writeAsStringSync('{"u1": ');
    expect(await journal.read(), isEmpty);
    await journal.write('u2', 'x');
    expect(await journal.read(), {'u2': 'x'});
  });
}
