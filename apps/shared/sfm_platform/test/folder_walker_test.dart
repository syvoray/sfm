// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:path/path.dart' as p;
import 'package:sfm_platform/sfm_platform.dart';

bool _isRoot() =>
    !Platform.isWindows && (Process.runSync('id', ['-u']).stdout as String).trim() == '0';

void main() {
  late Directory root;
  setUp(() => root = Directory.systemTemp.createTempSync('sfm-walk-'));
  tearDown(() => root.deleteSync(recursive: true));

  File write(String relative, String content, DateTime modified) {
    final file = File(p.joinAll([root.path, ...relative.split('/')]))
      ..createSync(recursive: true)
      ..writeAsStringSync(content);
    file.setLastModifiedSync(modified);
    return file;
  }

  test('walkFolder keeps structure and modification times', () async {
    write('Docs/2023/contract.pdf', '12345', DateTime.utc(2023, 5, 1, 12));
    write('Docs/notes.txt', 'hi', DateTime.utc(2024, 1, 2, 3, 4, 5));
    write('top.txt', 'x', DateTime.utc(2020, 7, 8, 9, 10, 11));
    Directory(p.join(root.path, 'Empty')).createSync();

    final scan = await walkFolder(root.path);

    expect(scan.path, root.path);
    expect(scan.name, p.basename(root.path));
    expect(scan.skipped, 0);
    expect(scan.entries.map((e) => (e.relativePath, e.isDirectory)).toList(), [
      ('Docs', true),
      ('Docs/2023', true),
      ('Docs/2023/contract.pdf', false),
      ('Docs/notes.txt', false),
      ('Empty', true),
      ('top.txt', false),
    ]);
    final contract = scan.entries.singleWhere((e) => e.relativePath == 'Docs/2023/contract.pdf');
    expect(contract.size, 5);
    expect(contract.modified.toUtc(), DateTime.utc(2023, 5, 1, 12));
    final top = scan.entries.singleWhere((e) => e.relativePath == 'top.txt');
    expect(top.modified.toUtc(), DateTime.utc(2020, 7, 8, 9, 10, 11));
  });

  test('walkFolder keeps the modification time of folders', () async {
    write('Docs/a.txt', 'a', DateTime.utc(2023));
    // Set after the folder's content, which would change it; touch -t reads local time.
    Process.runSync('touch', ['-m', '-t', '202202020202.02', p.join(root.path, 'Docs')]);
    final scan = await walkFolder(root.path);
    final docs = scan.entries.singleWhere((e) => e.relativePath == 'Docs');
    expect(
      (docs.isDirectory, docs.size, docs.modified.toUtc()),
      (true, 0, DateTime(2022, 2, 2, 2, 2, 2).toUtc()),
    );
  }, skip: Platform.isWindows ? 'touch is POSIX' : false);

  test('walkFolder does not follow symbolic links', () async {
    write('a.txt', 'a', DateTime.utc(2022));
    Link(p.join(root.path, 'loop')).createSync(root.path);
    Link(p.join(root.path, 'alias.txt')).createSync(p.join(root.path, 'a.txt'));

    final scan = await walkFolder(root.path).timeout(const Duration(seconds: 10));

    expect(scan.entries.map((e) => e.relativePath), ['a.txt']);
    expect(scan.skipped, 2);
  }, skip: Platform.isWindows ? 'creating links needs developer mode on Windows' : false);

  test('walkFolder skips junk and counts unreadable entries', () async {
    write('keep.txt', 'k', DateTime.utc(2022));
    for (final junk in ['.DS_Store', 'Thumbs.db', 'desktop.ini', '._keep.txt', 'sub/.DS_Store']) {
      write(junk, 'j', DateTime.utc(2022));
    }
    final locked = Directory(p.join(root.path, 'locked'))..createSync();
    File(p.join(locked.path, 'secret.txt')).writeAsStringSync('s');
    Process.runSync('chmod', ['000', locked.path]);
    addTearDown(() => Process.runSync('chmod', ['755', locked.path]));

    final scan = await walkFolder(root.path);

    expect(scan.entries.map((e) => e.relativePath), ['keep.txt', 'sub']);
    expect(scan.skipped, 1);
  }, skip: Platform.isWindows || _isRoot() ? 'needs POSIX permissions and a non-root user' : false);

  test('describeFile reads name, size and modification time', () async {
    final file = write('Relatório final.pdf', '12345', DateTime.utc(2021, 3, 4, 5, 6, 7));
    final described = await describeFile(file.path);
    expect(described.path, file.path);
    expect(described.name, 'Relatório final.pdf');
    expect(described.size, 5);
    expect(described.modified.toUtc(), DateTime.utc(2021, 3, 4, 5, 6, 7));
    expect(described.mimeType, isNull);
  });

  test('walkFolder leaves out, counted, what a folder it can list but not search holds', () async {
    final listed = Directory('${root.path}/listed')..createSync();
    File('${listed.path}/a.txt').writeAsStringSync('hello');
    // r--: listing works, reading what is inside does not (FileStat.stat answers notFound).
    Process.runSync('chmod', ['444', listed.path]);
    addTearDown(() => Process.runSync('chmod', ['755', listed.path]));
    final scan = await walkFolder(root.path);
    expect(scan.entries.map((e) => e.relativePath), ['listed']);
    expect(scan.skipped, 1);
  }, skip: Platform.isWindows || _isRoot() ? 'needs POSIX permissions and a non-root user' : false);

  test('describeFile refuses what it cannot read', () async {
    await expectLater(
      describeFile('${root.path}/missing.pdf'),
      throwsA(isA<FileSystemException>()),
    );
  });
}
