// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:path/path.dart' as p;
import 'package:sfm_platform/sfm_platform.dart';

void main() {
  late Directory dir;
  setUp(() => dir = Directory.systemTemp.createTempSync('sfm-pick-'));
  tearDown(() => dir.deleteSync(recursive: true));

  File make(String name, String content) =>
      File(p.join(dir.path, name))..writeAsStringSync(content);

  test('pickFiles describes every chosen file', () async {
    final a = make('a.pdf', '12345');
    final b = make('b.txt', 'hi');
    final pickers = FilePickers(
      openFiles: () async => [a.path, b.path],
      openFile: () async => fail('the single picker must not be used'),
    );
    final files = await pickers.pickFiles(allowMultiple: true);
    expect(files.map((f) => (f.path, f.name, f.size)).toList(), [
      (a.path, 'a.pdf', 5),
      (b.path, 'b.txt', 2),
    ]);
  });

  test('pickFiles with allowMultiple false uses the single picker', () async {
    final a = make('a.pdf', '12345');
    final pickers = FilePickers(
      openFiles: () async => fail('the multiple picker must not be used'),
      openFile: () async => a.path,
    );
    expect((await pickers.pickFiles(allowMultiple: false)).single.name, 'a.pdf');
  });

  test('pickFiles returns an empty list when cancelled', () async {
    final pickers = FilePickers(openFile: () async => null);
    expect(await pickers.pickFiles(allowMultiple: false), isEmpty);
  });

  test('pickFolder walks the chosen folder', () async {
    make('inside.txt', 'x');
    final scan = await FilePickers(directory: () async => dir.path).pickFolder();
    expect(scan!.entries.map((e) => e.relativePath), ['inside.txt']);
  });

  test('pickFolder returns null when cancelled', () async {
    expect(await FilePickers(directory: () async => null).pickFolder(), isNull);
  });

  test('pickSaveLocation passes the suggested name and returns the chosen path', () async {
    String? asked;
    final pickers = FilePickers(
      saveLocation: (name) async {
        asked = name;
        return '/home/ana/Downloads/contract.pdf';
      },
    );
    expect(await pickers.pickSaveLocation('contract.pdf'), '/home/ana/Downloads/contract.pdf');
    expect(asked, 'contract.pdf');
  });

  test('pickFiles leaves out a chosen file it cannot read', () async {
    final dir = Directory.systemTemp.createTempSync('sfm-pick-');
    addTearDown(() => dir.deleteSync(recursive: true));
    final kept = File('${dir.path}/a.txt')..writeAsStringSync('a');
    final pickers = FilePickers(openFiles: () async => [kept.path, '${dir.path}/gone.txt']);
    expect((await pickers.pickFiles(allowMultiple: true)).map((f) => f.name), ['a.txt']);
  });
}
