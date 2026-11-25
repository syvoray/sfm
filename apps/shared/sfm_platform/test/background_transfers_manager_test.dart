// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// P08's TransferManager (the real one) over MobilePlatformServices, with the fake transfer engine
// and probe in place of background_downloader and the network.

import 'dart:async';
import 'dart:io';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_core/platform.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_core/testing.dart';
import 'package:sfm_platform/sfm_platform.dart';
import 'package:sfm_platform/testing.dart';

/// A server that does not answer while the process still lives.
class _HangingProbe implements OffsetProbe {
  var asked = 0;

  @override
  Future<TusOffset> offset(Uri uploadUrl) {
    asked++;
    return Completer<TusOffset>().future;
  }

  @override
  Future<String?> finish(Uri uploadUrl, int size) => Completer<String?>().future;
}

Future<void> until(bool Function() condition) async {
  for (var i = 0; i < 400; i++) {
    if (condition()) {
      return;
    }
    await Future<void>.delayed(const Duration(milliseconds: 5));
  }
  fail('condition not met within 2 s');
}

void main() {
  late SfmFakeServer server;
  late Directory dir;
  late MemoryLocalCache cache;
  late ProviderContainer c;
  late FakeAccount admin;
  late FakeTransferEngine engine;
  late FakeOffsetProbe probe;
  late MobilePlatformServices mobile;
  final tokens = <String, MemoryTokenStore>{};

  setUp(() async {
    dir = await Directory.systemTemp.createTemp('sfm-manager');
    server = SfmFakeServer();
    cache = MemoryLocalCache(downloadsDir: dir, now: () => server.now);
    admin = server.seedAdmin();
    c = ProviderContainer.test(
      retry: (_, _) => null,
      overrides: [
        localCacheProvider.overrideWithValue(cache),
        apiAdapterProvider.overrideWithValue(server.adapter()),
        tokenStoreFactoryProvider.overrideWithValue(
          (id) => tokens.putIfAbsent(id, MemoryTokenStore.new),
        ),
        platformServicesProvider.overrideWithValue(FakePlatformServices()),
        clockProvider.overrideWithValue(() => server.now),
      ],
    );
    await c.read(sessionControllerProvider.future);
    await c.read(sessionControllerProvider.notifier).connect(Uri.parse('http://nas.local:8080'));
    await c
        .read(sessionControllerProvider.notifier)
        .signIn(email: 'admin@example.com', password: SfmFakeServer.defaultPassword);
    engine = FakeTransferEngine();
    probe = FakeOffsetProbe();
    mobile = MobilePlatformServices(
      SfmPlatform.android,
      MobileComponents(
        channel: SfmNativeChannel(),
        pickers: FilePickers(openFiles: () async => const [], openFile: () async => null),
        transfers: ResumableTransfers(engine: engine, probe: probe, backoff: (_) => Duration.zero),
        notifier: LocalNotifier(backend: FakeNotificationBackend()),
        opener: FileOpener(),
        picksAreCopies: true,
      ),
    );
  });

  tearDown(() async {
    await server.close();
    await dir.delete(recursive: true);
  });

  Future<(TransferManager, String, File)> handedOver() async {
    final serverId = (await c.read(serverConnectionProvider.future)).current!.id;
    final m = TransferManager(
      api: c.read(apiProvider)!,
      cache: cache,
      serverId: serverId,
      platform: mobile,
      now: () => server.now,
    );
    addTearDown(m.dispose);
    await m.start();
    // A copy Android's picker made (picksAreCopies: true marks it temporary).
    final copy = File('${dir.path}/picker/a.bin')
      ..createSync(recursive: true)
      ..writeAsBytesSync(List<int>.filled(100, 7));
    final picked = PickedFile(
      path: copy.path,
      name: 'a.bin',
      size: 100,
      modified: DateTime.utc(2024),
      temporary: true,
    );
    final id = (await m.uploadFiles([picked], parentId: admin.rootId)).single;
    await until(() => engine.uploads.isNotEmpty);
    await until(() => m.current.single.status == TransferStatus.running);
    return (m, id, copy);
  }

  test('pausing a background upload keeps the picked copy for the resume', () async {
    final (m, id, copy) = await handedOver();
    await m.pause(id);
    await until(() => m.current.single.status == TransferStatus.paused);
    await Future<void>.delayed(const Duration(milliseconds: 50));
    expect(copy.existsSync(), isTrue, reason: 'pause deleted the only copy of the picked file');
  });

  test('an upload whose retry wait is cut by a restart goes on after the restart', () async {
    // Process 1: the PATCH fails (network down) and the chain asks the server for its offset;
    // the probe does not answer before the process dies (iOS suspends then kills the app).
    final serverId = (await c.read(serverConnectionProvider.future)).current!.id;
    final hanging = _HangingProbe();
    final engine1 = FakeTransferEngine();
    final disk = MemoryTransferJournal();
    final before = MobilePlatformServices(
      SfmPlatform.ios,
      MobileComponents(
        channel: SfmNativeChannel(),
        pickers: FilePickers(openFiles: () async => const [], openFile: () async => null),
        transfers: ResumableTransfers(engine: engine1, probe: hanging, journal: disk),
        notifier: LocalNotifier(backend: FakeNotificationBackend()),
        opener: FileOpener(),
      ),
    );
    final first = TransferManager(
      api: c.read(apiProvider)!,
      cache: cache,
      serverId: serverId,
      platform: before,
      now: () => server.now,
    );
    await first.start();
    final source = File('${dir.path}/a.bin')..writeAsBytesSync(List<int>.filled(100, 7));
    final id = (await first.uploadFiles([
      PickedFile(path: source.path, name: 'a.bin', size: 100, modified: DateTime.utc(2024)),
    ], parentId: admin.rootId)).single;
    await until(() => engine1.uploads.isNotEmpty);
    final attempt = engine1.uploads.single;
    engine1.emit(EngineStatus(attempt.taskId, attempt.metaData, state: EngineState.failed));
    await until(() => hanging.asked > 0);
    await first.dispose(); // the process dies; the plugin delivered the failure already

    // Process 2: a new engine (the plugin holds no task for the job) and a new manager.
    final engine2 = FakeTransferEngine();
    final after = MobilePlatformServices(
      SfmPlatform.ios,
      MobileComponents(
        channel: SfmNativeChannel(),
        pickers: FilePickers(openFiles: () async => const [], openFile: () async => null),
        transfers: ResumableTransfers(
          engine: engine2,
          probe: FakeOffsetProbe()..offsets.add(const TusOffsetKnown(0)),
          journal: disk,
          backoff: (_) => Duration.zero,
        ),
        notifier: LocalNotifier(backend: FakeNotificationBackend()),
        opener: FileOpener(),
      ),
    );
    final second = TransferManager(
      api: c.read(apiProvider)!,
      cache: cache,
      serverId: serverId,
      platform: after,
      now: () => server.now,
    );
    addTearDown(second.dispose);
    await second.start();
    await Future<void>.delayed(const Duration(milliseconds: 300));
    final t = second.current.singleWhere((t) => t.id == id);
    expect(
      (t.status != TransferStatus.running || engine2.uploads.isNotEmpty),
      isTrue,
      reason: 'the upload stays running forever: no plugin task, no retry chain, no update',
    );
  });

  test('an upload the system canceled (iOS force quit) is not a user cancel', () async {
    final (m, _, copy) = await handedOver();
    // After a force quit, iOS cancels the session's tasks; on the next launch the plugin reports
    // NSURLErrorCancelled without resume data as TaskStatus.canceled (UrlSessionDelegate.swift).
    final first = engine.uploads.single;
    probe.offsets.add(const TusOffsetKnown(40));
    engine.emit(EngineStatus(first.taskId, first.metaData, state: EngineState.canceled));
    await Future<void>.delayed(const Duration(milliseconds: 100));
    expect(
      (m.current.single.status, copy.existsSync()),
      (TransferStatus.running, true),
      reason: 'the upload ends canceled and its picked copy is deleted, nobody canceled it',
    );
  });

  test('a paused background download completes once resumed', () async {
    final serverId = (await c.read(serverConnectionProvider.future)).current!.id;
    final m = TransferManager(
      api: c.read(apiProvider)!,
      cache: cache,
      serverId: serverId,
      platform: mobile,
      now: () => server.now,
    );
    addTearDown(m.dispose);
    await m.start();
    final a = server.seedFile(admin, admin.rootId, 'a.txt', 'hello'.codeUnits);
    final file = (await c.read(filesRepositoryProvider).file(a.id)).value;
    final id = await m.download(file);
    await until(() => engine.downloads.isNotEmpty);
    await m.pause(id);
    await m.resume(id);
    await until(() => engine.downloads.length == 2);
    final again = engine.downloads.last;
    File(again.destinationPath)
      ..createSync(recursive: true)
      ..writeAsStringSync('hello'); // what the plugin wrote
    engine
      ..emit(EngineProgress(again.taskId, again.metaData, fraction: 1, expectedBytes: 5))
      ..emit(EngineStatus(again.taskId, again.metaData, state: EngineState.complete));
    await Future<void>.delayed(const Duration(milliseconds: 100));
    expect(
      m.current.single.status,
      TransferStatus.completed,
      reason: 'the resumed download finished, but the transfer stays running forever',
    );
  });

  test('a paused background upload completes once resumed', () async {
    final (m, id, _) = await handedOver();
    await m.pause(id);
    await m.resume(id);
    await until(() => engine.uploads.length == 2);
    final again = engine.uploads.last;
    engine.emit(
      EngineStatus(
        again.taskId,
        again.metaData,
        state: EngineState.complete,
        httpStatus: 204,
        headers: const {'sfm-file-id': 'node-1'},
      ),
    );
    await Future<void>.delayed(const Duration(milliseconds: 100));
    expect(
      m.current.single.status,
      TransferStatus.completed,
      reason: 'the resumed upload finished, but the transfer stays running forever',
    );
  });
}
