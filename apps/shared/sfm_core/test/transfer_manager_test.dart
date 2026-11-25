// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_core/platform.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_core/testing.dart';

import 'support.dart';

void main() {
  late CoreHarness h;
  late FakeAccount admin;
  late ProviderContainer c;
  late Directory src;
  setUp(() async {
    h = await CoreHarness.create();
    admin = h.server.seedAdmin();
    c = h.container();
    await signedIn(c);
    src = await Directory.systemTemp.createTemp('sfm-src');
  });
  tearDown(() async {
    await src.delete(recursive: true);
    await h.dispose();
  });

  List<int> bytes(int n) => List<int>.generate(n, (i) => i % 251);
  PickedFile picked(String relative, int size, DateTime modified) {
    final f = File('${src.path}/$relative')
      ..createSync(recursive: true)
      ..writeAsBytesSync(bytes(size));
    return PickedFile(path: f.path, name: relative.split('/').last, size: size, modified: modified);
  }

  Future<TransferManager> manager({
    int chunkSize = 16,
    List<Duration> retryDelays = const [Duration.zero, Duration.zero],
  }) async {
    final serverId = (await c.read(serverConnectionProvider.future)).current!.id;
    final m = TransferManager(
      api: c.read(apiProvider)!,
      cache: h.cache,
      serverId: serverId,
      platform: h.platform,
      now: () => h.server.now,
      chunkSize: chunkSize,
      retryDelays: retryDelays,
    );
    addTearDown(m.dispose);
    await m.start();
    return m;
  }

  Future<Transfer> settled(TransferManager m, String id) => m.transfers
      .map((list) => list.firstWhere((t) => t.id == id))
      .firstWhere(
        (t) => const {
          TransferStatus.completed,
          TransferStatus.failed,
          TransferStatus.paused,
        }.contains(t.status),
      );

  test('uploads a picked file with its modification time', () async {
    final m = await manager();
    final id = (await m.uploadFiles([
      picked('a.txt', 40, DateTime.utc(2023, 5, 1, 12)),
    ], parentId: admin.rootId)).single;
    final done = await settled(m, id);
    expect((done.status, done.bytesDone, done.bytesTotal), (TransferStatus.completed, 40, 40));
    expect(h.server.contentOf(done.fileId!), bytes(40));
    expect(h.server.nodeAt(admin, '/a.txt')!.clientMTime, DateTime.utc(2023, 5, 1, 12));
  });

  test('planFolderUpload lists folders before their files', () {
    final t = DateTime.utc(2024);
    final plan = planFolderUpload(
      PickedFolder(
        path: '/d/Docs',
        name: 'Docs',
        skipped: 0,
        entries: [
          PickedFolderEntry(relativePath: '2023', isDirectory: true, size: 0, modified: t),
          PickedFolderEntry(
            relativePath: '2023/contract.pdf',
            isDirectory: false,
            size: 5,
            modified: t,
          ),
          PickedFolderEntry(relativePath: '2023/Q1', isDirectory: true, size: 0, modified: t),
          PickedFolderEntry(relativePath: 'notes.txt', isDirectory: false, size: 3, modified: t),
        ],
      ),
    );
    expect(plan.folders, ['', '2023', '2023/Q1']);
    expect(plan.files.map((e) => e.relativePath), ['2023/contract.pdf', 'notes.txt']);
  });

  PickedFolder docsFolder() {
    picked('Docs/2023/contract.pdf', 5, DateTime.utc(2023, 5, 1));
    picked('Docs/notes.txt', 3, DateTime.utc(2024, 1, 2));
    return PickedFolder(
      path: '${src.path}/Docs',
      name: 'Docs',
      skipped: 0,
      entries: [
        PickedFolderEntry(
          relativePath: '2023',
          isDirectory: true,
          size: 0,
          modified: DateTime.utc(2023),
        ),
        PickedFolderEntry(
          relativePath: '2023/contract.pdf',
          isDirectory: false,
          size: 5,
          modified: DateTime.utc(2023, 5, 1),
        ),
        PickedFolderEntry(
          relativePath: 'notes.txt',
          isDirectory: false,
          size: 3,
          modified: DateTime.utc(2024, 1, 2),
        ),
      ],
    );
  }

  test("uploadFolder recreates the tree and sends each file's modification time", () async {
    final m = await manager();
    final ids = await m.uploadFolder(docsFolder(), parentId: admin.rootId);
    for (final id in ids) {
      expect((await settled(m, id)).status, TransferStatus.completed);
    }
    expect(
      h.server.nodeAt(admin, '/Docs/2023/contract.pdf')!.clientMTime,
      DateTime.utc(2023, 5, 1),
    );
    expect(h.server.nodeAt(admin, '/Docs/notes.txt')!.clientMTime, DateTime.utc(2024, 1, 2));
  });

  test('uploading the same folder again reuses the folders', () async {
    final m = await manager();
    for (var round = 0; round < 2; round++) {
      for (final id in await m.uploadFolder(docsFolder(), parentId: admin.rootId)) {
        expect((await settled(m, id)).status, TransferStatus.completed);
      }
    }
    final docs = await c.read(nodesRepositoryProvider).children(admin.rootId);
    expect(docs.value.items.map((n) => n.name), ['Docs']);
    expect(h.server.versionCountOf(h.server.nodeAt(admin, '/Docs/2023/contract.pdf')!.id), 2);
  });

  test('unfinished uploads resume at start from the server offset', () async {
    final api = c.read(apiProvider)!;
    final file = picked('big.bin', 40, DateTime.utc(2023));
    final created = await api.uploads.create(name: 'big.bin', length: 40, parentId: admin.rootId);
    h.server.failPatchAfter(16);
    await expectLater(
      api.uploads.send(created, file.path, chunkSize: 40),
      throwsA(isA<SfmApiException>()),
    );
    final serverId = (await c.read(serverConnectionProvider.future)).current!.id;
    await h.cache.saveTransfer(
      serverId,
      't1',
      jsonEncode(
        Transfer(
          id: 't1',
          kind: TransferKind.upload,
          status: TransferStatus.running,
          name: 'big.bin',
          localPath: file.path,
          bytesDone: 16,
          bytesTotal: 40,
          createdAt: h.server.now,
          parentId: admin.rootId,
          uploadUrl: created.url,
        ).toJson(),
      ),
    );
    final m = await manager(chunkSize: 40);
    final done = await settled(m, 't1');
    expect(done.status, TransferStatus.completed);
    expect(h.server.contentOf(done.fileId!), bytes(40));
    expect(h.server.count('POST', '/v1/uploads'), 1);
    expect(h.server.requests.where((r) => r.method == 'PATCH').last.header('upload-offset'), '16');
  });

  test('a transient failure is retried; a refused upload fails with its code', () async {
    final m = await manager();
    h.server.failNext('POST', '/v1/uploads', FakeResponse.problem(503, 'unavailable'));
    final ok = (await m.uploadFiles([
      picked('b.txt', 4, DateTime.utc(2023)),
    ], parentId: admin.rootId)).single;
    expect((await settled(m, ok)).status, TransferStatus.completed);
    final refused = (await m.uploadFiles(
      [picked('b.txt', 4, DateTime.utc(2023))],
      parentId: admin.rootId,
      onConflict: 'fail',
    )).single;
    expect(
      ((await settled(m, refused)).status, (await settled(m, refused)).errorCode),
      (TransferStatus.failed, 'name_conflict'),
    );
  });

  test('an unreachable server stalls the upload after the retries', () async {
    final m = await manager();
    h.server.offline = true;
    final id = (await m.uploadFiles([
      picked('c.txt', 4, DateTime.utc(2023)),
    ], parentId: admin.rootId)).single;
    final failed = await settled(m, id);
    expect(
      (failed.status, failed.errorCode, failed.attempts),
      (TransferStatus.failed, 'upload_stalled', 3),
    );
  });

  test('pause keeps the server offset and resume continues from it', () async {
    final m = await manager();
    final id = (await m.uploadFiles([
      picked('d.bin', 64, DateTime.utc(2023)),
    ], parentId: admin.rootId)).single;
    await m.transfers.firstWhere((l) => l.single.bytesDone >= 16);
    await m.pause(id);
    expect((await settled(m, id)).status, TransferStatus.paused);
    await m.resume(id);
    final done = await m.transfers
        .map((l) => l.single)
        .firstWhere((t) => t.status == TransferStatus.completed);
    expect(h.server.contentOf(done.fileId!), bytes(64));
    expect(h.server.count('POST', '/v1/uploads'), 1);
  });

  test('with background transfers the platform gets the upload URL, not the token', () async {
    h.platform.capabilities = const PlatformCapabilities(
      dragAndDrop: false,
      folderUpload: false,
      backgroundTransfers: true,
      shareIntake: true,
      revealInFileManager: false,
      saveAs: false,
    );
    final m = await manager();
    final id = (await m.uploadFiles([
      picked('e.txt', 5, DateTime.utc(2023)),
    ], parentId: admin.rootId)).single;
    await until(() => h.platform.backgroundTransfers.uploads.isNotEmpty);
    final task = h.platform.backgroundTransfers.uploads.single;
    expect((task.id, task.size, task.offset, task.displayName), (id, 5, 0, 'e.txt'));
    expect(task.uploadUrl.toString(), startsWith('http://nas.local:8080/v1/uploads/'));
    expect(h.server.requests.where((r) => r.method == 'PATCH'), isEmpty);
    h.platform.backgroundTransfers.emit(
      TransferUpdate(
        taskId: id,
        state: TransferState.completed,
        bytesDone: 5,
        bytesTotal: 5,
        fileId: 'n1',
      ),
    );
    expect((await settled(m, id)).fileId, 'n1');
  });

  test('downloads go into the cache and count toward its limit', () async {
    final a = h.server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('hello'));
    final file = (await c.read(filesRepositoryProvider).file(a.id)).value;
    final m = await manager();
    final id = await m.download(file);
    expect((await settled(m, id)).status, TransferStatus.completed);
    final serverId = (await c.read(serverConnectionProvider.future)).current!.id;
    expect(
      File((await h.cache.downloadedPath(serverId, a.id, file.versionId))!).readAsStringSync(),
      'hello',
    );
    expect(await h.cache.downloadsSize(), 5);
  });

  test('an unexpected error fails the transfer instead of leaving it running', () async {
    final a = h.server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('hello'));
    final file = (await c.read(filesRepositoryProvider).file(a.id)).value;
    final serverId = (await c.read(serverConnectionProvider.future)).current!.id;
    final m = TransferManager(
      api: c.read(apiProvider)!,
      cache: _BrokenCache(downloadsDir: h.dir),
      serverId: serverId,
      platform: h.platform,
      now: () => h.server.now,
    );
    addTearDown(m.dispose);
    final reported = <Object>[];
    late Transfer done;
    await runZonedGuarded(() async {
      await m.start();
      done = await settled(m, await m.download(file));
    }, (e, _) => reported.add(e));
    expect((done.status, done.errorCode), (TransferStatus.failed, 'unexpected'));
    expect(reported, [isA<StateError>()]); // still reported, for the logs
  });

  test('a background download that cannot be recorded fails too', () async {
    h.platform.capabilities = const PlatformCapabilities(
      dragAndDrop: false,
      folderUpload: false,
      backgroundTransfers: true,
      shareIntake: true,
      revealInFileManager: false,
      saveAs: false,
    );
    final a = h.server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('hello'));
    final file = (await c.read(filesRepositoryProvider).file(a.id)).value;
    final serverId = (await c.read(serverConnectionProvider.future)).current!.id;
    final m = TransferManager(
      api: c.read(apiProvider)!,
      cache: _BrokenCache(downloadsDir: h.dir),
      serverId: serverId,
      platform: h.platform,
      now: () => h.server.now,
    );
    addTearDown(m.dispose);
    final reported = <Object>[];
    late Transfer done;
    await runZonedGuarded(() async {
      await m.start();
      final id = await m.download(file);
      await until(() => h.platform.backgroundTransfers.downloads.isNotEmpty);
      h.platform.backgroundTransfers.emit(
        TransferUpdate(taskId: id, state: TransferState.completed, bytesDone: 5, bytesTotal: 5),
      );
      done = await settled(m, id);
    }, (e, _) => reported.add(e));
    expect((done.status, done.errorCode), (TransferStatus.failed, 'unexpected'));
    expect(reported, [isA<StateError>()]);
  });

  test('a copy made for the pick goes once its upload is done or canceled, not before', () async {
    final m = await manager();
    var picks = 0;
    PickedFile copy(String name, int size) {
      final f = picked('picker/${picks++}/$name', size, DateTime.utc(2023));
      return PickedFile(
        path: f.path,
        name: f.name,
        size: f.size,
        modified: f.modified,
        temporary: true,
      );
    }

    final done = copy('done.bin', 8);
    final kept = picked('mine.bin', 8, DateTime.utc(2023)); // the user's own file
    final ids = await m.uploadFiles([done, kept], parentId: admin.rootId);
    for (final id in ids) {
      expect((await settled(m, id)).status, TransferStatus.completed);
    }
    await until(() => !File(done.path).parent.existsSync()); // the file and the picker's folder
    expect(File(kept.path).existsSync(), isTrue);
    h.server.seedFile(admin, admin.rootId, 'clash.bin', [1]);
    final refused = copy('clash.bin', 4);
    final id = (await m.uploadFiles([refused], parentId: admin.rootId, onConflict: 'fail')).single;
    expect((await settled(m, id)).status, TransferStatus.failed);
    expect(File(refused.path).existsSync(), isTrue); // kept for Try again
    await m.cancel(id);
    await until(() => !File(refused.path).existsSync());
  });

  test('cancel abandons the upload on the server; retry starts a failed one again', () async {
    final m = await manager();
    final id = (await m.uploadFiles([
      picked('f.bin', 64, DateTime.utc(2023)),
    ], parentId: admin.rootId)).single;
    await m.transfers.firstWhere((l) => l.single.uploadUrl != null && l.single.bytesDone >= 16);
    await m.cancel(id);
    expect(m.current.single.status, TransferStatus.canceled);
    expect(h.server.count('DELETE', m.current.single.uploadUrl!.path), 1);
    await m.clearFinished();
    expect(m.current, isEmpty);
    final serverId = (await c.read(serverConnectionProvider.future)).current!.id;
    expect(await h.cache.transfers(serverId), isEmpty);
    final clash = h.server.seedFile(admin, admin.rootId, 'g.txt', [9]);
    final refused = (await m.uploadFiles(
      [picked('g.txt', 4, DateTime.utc(2023))],
      parentId: admin.rootId,
      onConflict: 'fail',
    )).single;
    expect((await settled(m, refused)).errorCode, 'name_conflict');
    await c.read(nodesRepositoryProvider).trash(clash.id); // the name is free again
    await m.retry(refused);
    final done = await m.transfers
        .map((l) => l.single)
        .firstWhere((t) => t.status == TransferStatus.completed);
    expect((done.errorCode, done.attempts), (null, 0));
  });

  test('two uploads run at a time; the rest wait in order', () async {
    final m = await manager();
    final ids = await m.uploadFiles([
      for (var i = 0; i < 3; i++) picked('p$i.txt', 4, DateTime.utc(2023)),
    ], parentId: admin.rootId);
    expect(m.current.map((t) => t.status), [
      TransferStatus.running,
      TransferStatus.running,
      TransferStatus.queued,
    ]);
    for (final id in ids) {
      expect((await settled(m, id)).status, TransferStatus.completed);
    }
  });

  test(
    'save as writes where asked and leaves the cache alone; an expired URL is renewed',
    () async {
      final a = h.server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('hello'));
      final file = (await c.read(filesRepositoryProvider).file(a.id)).value;
      h.server.advance(const Duration(hours: 7));
      final m = await manager();
      final target = '${src.path}/out/a.txt';
      Directory('${src.path}/out').createSync();
      final id = await m.download(file, destinationPath: target);
      expect((await settled(m, id)).status, TransferStatus.completed);
      expect(File(target).readAsStringSync(), 'hello');
      expect(await h.cache.downloadsSize(), 0);
      expect(h.server.count('GET', '/v1/files/${a.id}'), 2);
    },
  );

  test('background downloads and failures come from the platform updates', () async {
    h.platform.capabilities = const PlatformCapabilities(
      dragAndDrop: false,
      folderUpload: false,
      backgroundTransfers: true,
      shareIntake: true,
      revealInFileManager: false,
      saveAs: false,
    );
    final a = h.server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('hello'));
    final file = (await c.read(filesRepositoryProvider).file(a.id)).value;
    final m = await manager();
    final id = await m.download(file);
    await until(() => h.platform.backgroundTransfers.downloads.isNotEmpty);
    final task = h.platform.backgroundTransfers.downloads.single;
    expect((task.id, task.url, task.displayName), (id, file.contentUrl, 'a.txt'));
    File(task.destinationPath).writeAsStringSync('hello'); // what the platform wrote
    h.platform.backgroundTransfers.emit(
      TransferUpdate(taskId: id, state: TransferState.queued, bytesDone: 0, bytesTotal: 5),
    );
    await pumpEventQueue();
    expect(m.current.single.status, TransferStatus.running); // in the system's queue: handed over
    h.platform.backgroundTransfers.emit(
      TransferUpdate(taskId: id, state: TransferState.completed, bytesDone: 5, bytesTotal: 5),
    );
    expect((await settled(m, id)).status, TransferStatus.completed);
    final serverId = (await c.read(serverConnectionProvider.future)).current!.id;
    expect(await h.cache.downloadedPath(serverId, a.id, file.versionId), task.destinationPath);
    h.platform.backgroundTransfers.emit(
      TransferUpdate(taskId: id, state: TransferState.failed, bytesDone: 0, bytesTotal: 5),
    );
    await pumpEventQueue();
    expect(m.current.single.status, TransferStatus.completed); // news after the end change nothing
    final up = (await m.uploadFiles([
      picked('u.txt', 3, DateTime.utc(2023)),
    ], parentId: admin.rootId)).single;
    await until(() => h.platform.backgroundTransfers.uploads.isNotEmpty);
    h.platform.backgroundTransfers.emit(
      TransferUpdate(
        taskId: up,
        state: TransferState.failed,
        bytesDone: 1,
        bytesTotal: 3,
        errorCode: 'disk_full',
      ),
    );
    final failed = await settled(m, up);
    expect(
      (failed.status, failed.errorCode, failed.bytesDone),
      (TransferStatus.failed, 'disk_full', 1),
    );
    await m.pause(id); // finished: nothing happens
    expect(h.platform.backgroundTransfers.canceled, isEmpty);
    // A copy made for the pick goes when the platform says its upload is done.
    final f = picked('picker/9/w.txt', 3, DateTime.utc(2023));
    final copy = PickedFile(
      path: f.path,
      name: f.name,
      size: f.size,
      modified: f.modified,
      temporary: true,
    );
    final sent = (await m.uploadFiles([copy], parentId: admin.rootId)).single;
    await until(() => h.platform.backgroundTransfers.uploads.length == 2);
    h.platform.backgroundTransfers.emit(
      TransferUpdate(taskId: sent, state: TransferState.completed, bytesDone: 3, bytesTotal: 3),
    );
    await until(() => !File(copy.path).existsSync());
  });

  test('forgetting every transfer stops them, those the platform carries too', () async {
    h.platform.capabilities = const PlatformCapabilities(
      dragAndDrop: false,
      folderUpload: false,
      backgroundTransfers: true,
      shareIntake: true,
      revealInFileManager: false,
      saveAs: false,
    );
    final a = h.server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('hello'));
    final file = (await c.read(filesRepositoryProvider).file(a.id)).value;
    final m = await manager();
    final id = await m.download(file);
    await until(() => h.platform.backgroundTransfers.downloads.isNotEmpty);
    await m.forgetAll();
    expect(m.current, isEmpty);
    expect(h.platform.backgroundTransfers.canceled, [id]);
  });

  test('a folder whose name a file holds fails with its files', () async {
    h.server.seedFile(admin, admin.rootId, 'Docs', [1]);
    final m = await manager();
    final ids = await m.uploadFolder(docsFolder(), parentId: admin.rootId);
    for (final id in ids) {
      final t = await settled(m, id);
      expect((t.status, t.errorCode), (TransferStatus.failed, 'name_conflict'));
    }
    expect(h.server.count('POST', '/v1/uploads'), 0);
  });

  test('a file whose folder failed has nowhere to go, even when retried', () async {
    h.server.seedFile(admin, admin.rootId, 'Docs', [1]);
    // A file of the same name in the root, which an upload without a parent would land on.
    final unrelated = h.server.seedFile(admin, admin.rootId, 'notes.txt', utf8.encode('mine'));
    final m = await manager();
    final ids = await m.uploadFolder(docsFolder(), parentId: admin.rootId);
    final notes = m.current.singleWhere((t) => ids.contains(t.id) && t.name == 'notes.txt');
    expect((notes.canRetry, notes.errorCode), (false, 'name_conflict'));
    await m.retry(notes.id);
    final again = await settled(m, notes.id);
    expect((again.status, again.errorCode), (TransferStatus.failed, 'name_conflict'));
    expect(h.server.count('POST', '/v1/uploads'), 0);
    expect(h.server.versionCountOf(unrelated.id), 1);
  });

  test('failed transfers can be retried unless the upload has no folder', () {
    Transfer t(TransferKind kind, TransferStatus status, String? parentId) => Transfer(
      id: 'x',
      kind: kind,
      status: status,
      name: 'a',
      localPath: '/a',
      bytesDone: 0,
      bytesTotal: 1,
      createdAt: DateTime.utc(2026),
      parentId: parentId,
    );
    expect(t(TransferKind.upload, TransferStatus.failed, 'p').canRetry, isTrue);
    expect(t(TransferKind.download, TransferStatus.failed, null).canRetry, isTrue);
    expect(t(TransferKind.upload, TransferStatus.failed, null).canRetry, isFalse);
    expect(t(TransferKind.upload, TransferStatus.paused, 'p').canRetry, isFalse);
  });

  group('a download resumed after the file changed starts over for the new version', () {
    late SfmFile v1;
    late String serverId;

    /// Where the part of version 1 is: the cache's place for it, or where the user chose.
    Future<String> stoppedAt600({required bool toCache}) async {
      final a = h.server.seedFile(admin, admin.rootId, 'r.bin', List.filled(2000, 1));
      v1 = (await c.read(filesRepositoryProvider).file(a.id)).value;
      serverId = (await c.read(serverConnectionProvider.future)).current!.id;
      final path = toCache
          ? await h.cache.downloadTarget(serverId, a.id, v1.versionId, 'r.bin')
          : '${src.path}/chosen/r.bin';
      // A first run got 600 bytes of version 1 and stopped (paused, or the app closed).
      File(path)
        ..createSync(recursive: true)
        ..writeAsBytesSync(List.filled(600, 1));
      final stopped = Transfer(
        id: 't1',
        kind: TransferKind.download,
        status: TransferStatus.paused,
        name: 'r.bin',
        localPath: path,
        bytesDone: 600,
        bytesTotal: 2000,
        createdAt: h.server.now,
        fileId: a.id,
        versionId: v1.versionId,
        toCache: toCache,
      );
      await h.cache.saveTransfer(serverId, 't1', jsonEncode(stopped.toJson()));
      // Another device saves version 2.
      h.server.seedFile(admin, admin.rootId, 'r.bin', List.filled(2000, 2));
      return path;
    }

    test('into the cache', () async {
      final part = await stoppedAt600(toCache: true);
      final m = await manager();
      await m.resume('t1');
      final done = await settled(m, 't1');
      expect((done.status, done.versionId == v1.versionId), (TransferStatus.completed, false));
      expect(File(done.localPath).readAsBytesSync(), List.filled(2000, 2));
      expect(await h.cache.downloadedPath(serverId, v1.id, done.versionId!), done.localPath);
      expect(await h.cache.downloadedPath(serverId, v1.id, v1.versionId), isNull);
      expect(File(part).parent.existsSync(), isFalse); // version 1's place is gone
    });

    test('to a place the user chose', () async {
      final target = await stoppedAt600(toCache: false);
      final m = await manager();
      await m.resume('t1');
      final done = await settled(m, 't1');
      expect((done.status, done.localPath), (TransferStatus.completed, target));
      expect(done.versionId, isNot(v1.versionId));
      expect(File(target).readAsBytesSync(), List.filled(2000, 2));
      expect(await h.cache.downloadsSize(), 0);
      expect(File(target).parent.existsSync(), isTrue); // the user's folder stays
    });

    test('also when a signed URL that expired is renewed', () async {
      final a = h.server.seedFile(admin, admin.rootId, 'r.bin', List.filled(2000, 1));
      final old = (await c.read(filesRepositoryProvider).file(a.id)).value;
      final id = (await c.read(serverConnectionProvider.future)).current!.id;
      // A part of version 1 where the cache keeps it (a download stopped and cleared).
      final part = await h.cache.downloadTarget(id, a.id, old.versionId, 'r.bin');
      File(part).writeAsBytesSync(List.filled(600, 1));
      h.server.seedFile(admin, admin.rootId, 'r.bin', List.filled(2000, 2));
      h.server.advance(const Duration(hours: 7)); // version 1's signed URL has expired
      final m = await manager();
      final done = await settled(m, await m.download(old));
      expect((done.status, done.versionId == old.versionId), (TransferStatus.completed, false));
      expect(File(done.localPath).readAsBytesSync(), List.filled(2000, 2));
    });
  });

  test('an upload the server forgot is made again; an unreadable file fails', () async {
    final m = await manager(chunkSize: 40);
    final file = picked('h.bin', 8, DateTime.utc(2023));
    final serverId = (await c.read(serverConnectionProvider.future)).current!.id;
    await m.dispose();
    await h.cache.saveTransfer(
      serverId,
      't2',
      jsonEncode(
        Transfer(
          id: 't2',
          kind: TransferKind.upload,
          status: TransferStatus.queued,
          name: 'h.bin',
          localPath: file.path,
          bytesDone: 4,
          bytesTotal: 8,
          createdAt: h.server.now,
          parentId: admin.rootId,
          uploadUrl: Uri.parse('http://nas.local:8080/v1/uploads/gone'),
        ).toJson(),
      ),
    );
    final again = await manager(chunkSize: 40);
    final done = await settled(again, 't2');
    expect(done.status, TransferStatus.completed);
    expect(h.server.contentOf(done.fileId!), bytes(8));
    final missing = (await again.uploadFiles([
      PickedFile(path: '${src.path}/nope', name: 'nope', size: 1, modified: DateTime.utc(2023)),
    ], parentId: admin.rootId)).single;
    expect((await settled(again, missing)).errorCode, 'file_unreadable');
  });

  test('saved transfers keep their state across a restart; paused ones stay paused', () async {
    final m = await manager();
    final id = (await m.uploadFiles([
      picked('k.bin', 64, DateTime.utc(2023)),
    ], parentId: admin.rootId)).single;
    await m.transfers.firstWhere((l) => l.single.bytesDone >= 16);
    await m.pause(id);
    await m.dispose();
    final again = await manager();
    expect(again.current.single.status, TransferStatus.paused);
    await again.resume(id);
    expect((await settled(again, id)).status, TransferStatus.completed);
  });

  test('the provider makes a started manager for the current server', () async {
    final m = c.read(transferManagerProvider);
    final id = (await m.uploadFiles([
      picked('z.txt', 2, DateTime.utc(2023)),
    ], parentId: admin.rootId)).single;
    expect((await settled(m, id)).status, TransferStatus.completed);
  });

  test('planFolderUpload adds the folders a listing only implies', () {
    final t = DateTime.utc(2024);
    final plan = planFolderUpload(
      PickedFolder(
        path: '/d/A',
        name: 'A',
        skipped: 0,
        entries: [
          PickedFolderEntry(relativePath: 'x/y/z.txt', isDirectory: false, size: 1, modified: t),
          PickedFolderEntry(relativePath: 'p/q', isDirectory: true, size: 0, modified: t),
        ],
      ),
    );
    expect(plan.folders, ['', 'x', 'x/y', 'p', 'p/q']);
  });

  test('a folder there in another case is reused', () async {
    h.server.seedFolder(admin, admin.rootId, 'docs');
    final m = await manager();
    for (final id in await m.uploadFolder(docsFolder(), parentId: admin.rootId)) {
      expect((await settled(m, id)).status, TransferStatus.completed);
    }
    expect(h.server.nodeAt(admin, '/docs/notes.txt'), isNotNull);
    expect(
      (await c.read(nodesRepositoryProvider).children(admin.rootId)).value.items.map((n) => n.name),
      ['docs'],
    );
  });

  test('tries that move bytes do not count toward the stall', () async {
    final m = await manager(retryDelays: const [Duration.zero]); // one retry in a row only
    final file = picked('m.bin', 64, DateTime.utc(2023));
    var drops = 0;
    final sub = m.transfers.listen((list) {
      final t = list.firstOrNull;
      final url = t?.uploadUrl;
      // Drop the connection once after 16 bytes and once after 32: two failures, each after
      // progress.
      if (url != null && t!.bytesDone == 16 * (drops + 1) && drops < 2) {
        drops++;
        h.server.dropNext('PATCH', url.path);
      }
    });
    addTearDown(sub.cancel);
    final id = (await m.uploadFiles([file], parentId: admin.rootId)).single;
    final done = await settled(m, id);
    expect((done.status, drops), (TransferStatus.completed, 2));
    expect(h.server.contentOf(done.fileId!), bytes(64));
  });
}

/// A cache whose database fails when a download is recorded.
class _BrokenCache extends MemoryLocalCache {
  _BrokenCache({required super.downloadsDir});

  @override
  Future<void> recordDownload(String serverId, String fileId, String versionId, int size) =>
      throw StateError('database is locked');
}
