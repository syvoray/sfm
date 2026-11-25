// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:drift/drift.dart' show driftRuntimeOptions;
import 'package:drift/native.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_core/testing.dart';

typedef MakeCache = LocalCache Function(Directory dir, DateTime Function() now);

void main() {
  // A restart is two caches over one directory; drift warns about that in debug builds.
  driftRuntimeOptions.dontWarnAboutMultipleDatabases = true;
  final makers = <String, MakeCache>{
    'drift': (dir, now) => DriftLocalCache(
      SfmDatabase(NativeDatabase.memory()),
      downloadsDir: dir,
      downloadsLimit: 10,
      now: now,
    ),
    'memory': (dir, now) => MemoryLocalCache(downloadsDir: dir, downloadsLimit: 10, now: now),
  };

  for (final MapEntry(key: name, value: make) in makers.entries) {
    group(name, () {
      late Directory dir;
      late LocalCache cache;
      var clock = DateTime.utc(2026, 11, 22, 12);
      setUp(() async {
        dir = await Directory.systemTemp.createTemp('sfm-cache');
        clock = DateTime.utc(2026, 11, 22, 12);
        cache = make(dir, () => clock);
      });
      tearDown(() async {
        await cache.close();
        await dir.delete(recursive: true);
      });

      Future<void> download(String fileId, int size) async {
        final path = await cache.downloadTarget('s1', fileId, 'v1', '$fileId.bin');
        File(path).writeAsBytesSync(List.filled(size, 1));
        await cache.recordDownload('s1', fileId, 'v1', size);
        clock = clock.add(const Duration(minutes: 1));
      }

      test('entries are kept per server and key', () async {
        await cache.putEntry('s1', 'children:root:name', '{"items":[]}');
        expect((await cache.entry('s1', 'children:root:name'))!.json, '{"items":[]}');
        expect(
          (await cache.entry('s1', 'children:root:name'))!.savedAt,
          DateTime.utc(2026, 11, 22, 12),
        );
        expect(await cache.entry('s2', 'children:root:name'), isNull);
      });

      test('one current server at a time; forgetting a server drops its data', () async {
        final a = ServerRecord(
          id: 's1',
          baseUrl: Uri.parse('http://nas.local:8080'),
          name: 'nas.local',
          lastUsedAt: clock,
          current: true,
        );
        await cache.saveServer(a);
        await cache.saveServer(
          ServerRecord(
            id: 's2',
            baseUrl: Uri.parse('https://files.example.com'),
            name: 'files',
            lastUsedAt: clock.add(const Duration(hours: 1)),
            current: true,
          ),
        );
        expect((await cache.servers()).map((s) => (s.id, s.current)), [
          ('s2', true),
          ('s1', false),
        ]);
        await cache.putEntry('s1', 'me', '{}');
        await download('f1', 2);
        await cache.removeServer('s1');
        expect((await cache.servers()).map((s) => s.id), ['s2']);
        expect(await cache.entry('s1', 'me'), isNull);
        expect(await cache.downloadsSize(), 0);
        expect(Directory('${dir.path}/s1').existsSync(), isFalse); // the files too
      });

      test("clearing a server's data keeps the server and the other servers' data", () async {
        await cache.saveServer(
          ServerRecord(
            id: 's1',
            baseUrl: Uri.parse('http://nas.local:8080'),
            name: 'nas.local',
            lastUsedAt: clock,
            current: true,
          ),
        );
        await cache.putEntry('s1', 'me', '{}');
        await cache.putEntry('s2', 'me', '{}');
        await cache.saveTransfer('s1', 't1', '{}');
        await cache.saveTransfer('s2', 't2', '{}');
        await download('f1', 2);
        await cache.clearServerData('s1');
        expect((await cache.servers()).map((s) => s.id), ['s1']);
        expect(await cache.entry('s1', 'me'), isNull);
        expect(await cache.transfers('s1'), isEmpty);
        expect(await cache.downloadsSize(), 0);
        expect(Directory('${dir.path}/s1').existsSync(), isFalse);
        expect(await cache.entry('s2', 'me'), isNotNull);
        expect(await cache.transfers('s2'), ['{}']);
      });

      test('evicts least recently used downloads beyond the limit', () async {
        await download('f1', 6);
        await download('f2', 3);
        expect(
          await cache.downloadedPath('s1', 'f1', 'v1'),
          isNotNull,
        ); // f1 is now the most recent
        clock = clock.add(const Duration(minutes: 1));
        await download('f3', 4); // 13 bytes > 10: f2 goes
        expect(await cache.downloadedPath('s1', 'f2', 'v1'), isNull);
        expect(Directory('${dir.path}/s1/f2/v1').existsSync(), isFalse);
        expect(await cache.downloadsSize(), 10);
        await cache.setDownloadsLimit(4);
        expect(await cache.downloadedPath('s1', 'f1', 'v1'), isNull);
        expect(await cache.downloadedPath('s1', 'f3', 'v1'), isNotNull);
      });

      test('a download deleted outside the app reads as missing', () async {
        await download('f1', 2);
        File((await cache.downloadedPath('s1', 'f1', 'v1'))!).deleteSync();
        expect(await cache.downloadedPath('s1', 'f1', 'v1'), isNull);
        expect(await cache.downloadsSize(), 0);
      });

      test('downloads land under server, file and version, under a name any disk takes', () async {
        final path = await cache.downloadTarget('s1', 'f1', 'v1', 'a:b?.txt. ');
        expect(path, '${dir.path}/s1/f1/v1/a_b_.txt');
        File(path).writeAsStringSync('xy');
        final renamed = await cache.downloadTarget('s1', 'f1', 'v1', 'c.txt'); // same version
        expect(File(path).existsSync(), isFalse);
        File(renamed).writeAsStringSync('xy');
        // As after a restart: recordDownload finds the one file of the version.
        final again = make(dir, () => clock);
        addTearDown(again.close);
        await again.recordDownload('s1', 'f1', 'v1', 2);
        expect(await again.downloadedPath('s1', 'f1', 'v1'), renamed);
        expect(() => again.recordDownload('s1', 'f9', 'v1', 1), throwsA(isA<StateError>()));
        final other = await cache.downloadTarget('s1', 'f3', 'v1', 'x.txt');
        File(other).writeAsStringSync('x');
        File('${File(other).parent.path}/stray.part').writeAsStringSync('y'); // not ours
        expect(() => cache.recordDownload('s1', 'f3', 'v1', 1), throwsA(isA<StateError>()));
        expect(await cache.downloadTarget('s1', 'f2', 'v1', '..'), '${dir.path}/s1/f2/v1/file');
      });

      test('a download larger than the limit stays until the next one', () async {
        await download('f1', 3);
        await download('f2', 12);
        expect(await cache.downloadedPath('s1', 'f1', 'v1'), isNull);
        expect(await cache.downloadedPath('s1', 'f2', 'v1'), isNotNull);
        await download('f3', 1);
        expect(
          (await cache.downloadedPath('s1', 'f2', 'v1'), await cache.downloadsSize()),
          (null, 1),
        );
        await cache.clearDownloads();
        expect(await cache.downloadsSize(), 0);
        expect(dir.listSync(), isEmpty);
        expect(cache.downloadsLimit, 10);
      });

      test('servers keep every field; forgetting one keeps the others', () async {
        final record = ServerRecord(
          id: 's1',
          baseUrl: Uri.parse('https://nas.local:8443/sfm/'),
          name: 'NAS',
          instanceId: 'i1',
          lastUsedAt: clock,
        );
        await cache.saveServer(record);
        await cache.saveServer(record.copyWith(name: 'Casa', current: true));
        expect(await cache.servers(), [record.copyWith(name: 'Casa', current: true)]);
        await cache.saveServer(
          ServerRecord(id: 's2', baseUrl: Uri.parse('http://b'), name: 'b', lastUsedAt: clock),
        );
        expect((await cache.servers()).map((s) => s.id), [
          's1',
          's2',
        ]); // same moment: current first
        await cache.putEntry('s2', 'me', '{"v":1}');
        await cache.saveTransfer('s1', 't1', '{}');
        await cache.saveTransfer('s2', 't2', '{}');
        clock = clock.add(const Duration(minutes: 1));
        await cache.putEntry('s2', 'me', '{"v":2}');
        await cache.removeServer('s1');
        expect(await cache.entry('s2', 'me'), CachedEntry('{"v":2}', clock));
        expect(await cache.transfers('s1'), isEmpty);
        expect(await cache.transfers('s2'), ['{}']);
      });

      test(
        'transfers keep the order they were first saved in; ties go to the first record',
        () async {
          await cache.saveTransfer('s1', 'b', '"b1"');
          clock = clock.add(const Duration(minutes: 1));
          await cache.saveTransfer('s1', 'a', '"a1"');
          clock = clock.add(const Duration(minutes: 1));
          await cache.saveTransfer('s1', 'b', '"b2"');
          expect(await cache.transfers('s1'), ['"b2"', '"a1"']);
          // Two downloads at the same moment: recording the first again keeps it the older.
          Future<void> at(String fileId) async {
            final path = await cache.downloadTarget('s1', fileId, 'v1', '$fileId.bin');
            File(path).writeAsBytesSync([1, 2]);
            await cache.recordDownload('s1', fileId, 'v1', 2);
          }

          await at('f1');
          await at('f2');
          await at('f1');
          await cache.setDownloadsLimit(2);
          expect(await cache.downloadedPath('s1', 'f1', 'v1'), isNull);
          expect(await cache.downloadedPath('s1', 'f2', 'v1'), isNotNull);
        },
      );

      test('transfers and settings are stored as given', () async {
        await cache.saveTransfer('s1', 't1', '{"id":"t1"}');
        await cache.saveTransfer('s1', 't2', '{"id":"t2"}');
        await cache.saveTransfer('s1', 't1', '{"id":"t1","status":"paused"}');
        expect(await cache.transfers('s1'), ['{"id":"t1","status":"paused"}', '{"id":"t2"}']);
        await cache.deleteTransfer('t1');
        expect(await cache.transfers('s1'), ['{"id":"t2"}']);
        await cache.putSetting('settings.theme', 'dark');
        expect(await cache.setting('settings.theme'), 'dark');
      });
    });
  }

  test('the database file keeps everything across reopening', () async {
    final dir = await Directory.systemTemp.createTemp('sfm-db');
    addTearDown(() => dir.delete(recursive: true));
    final file = File('${dir.path}/sfm.sqlite');
    final first = DriftLocalCache(SfmDatabase(NativeDatabase(file)), downloadsDir: dir);
    await first.saveTransfer('s1', 't1', '{"id":"t1"}');
    await first.close();
    final second = DriftLocalCache(SfmDatabase(NativeDatabase(file)), downloadsDir: dir);
    expect(await second.transfers('s1'), ['{"id":"t1"}']);
    await second.close();
  });
}
