// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_core/platform.dart';
import 'package:sfm_platform/sfm_platform.dart';
import 'package:sfm_platform/src/core_bridge.dart';
import 'package:sfm_platform/testing.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
  const channel = MethodChannel(nativeChannelName);
  late List<MethodCall> calls;

  setUp(() {
    calls = [];
    messenger.setMockMethodCallHandler(channel, (call) async {
      calls.add(call);
      return switch (call.method) {
        'requestMicrophone' => false,
        'drainShares' => [
          {
            'id': 'b1',
            'items': [
              {'kind': 'text', 'text': 'hello'},
            ],
          },
        ],
        _ => null,
      };
    });
  });
  tearDown(() => messenger.setMockMethodCallHandler(channel, null));

  test('mobile capabilities', () {
    for (final platform in [SfmPlatform.android, SfmPlatform.ios]) {
      final services = MobilePlatformServices(platform, fakeMobileComponents());
      final c = services.capabilities;
      expect(services.platform, platform);
      expect(
        (
          c.dragAndDrop,
          c.folderUpload,
          c.backgroundTransfers,
          c.shareIntake,
          c.revealInFileManager,
          c.saveAs,
        ),
        (false, false, true, true, false, false),
      );
    }
  });

  test('constructing the services sends nothing to the platform', () {
    MobilePlatformServices(SfmPlatform.android, fakeMobileComponents());
    expect(calls, isEmpty);
  });

  test('a share reaches incomingShares as an IncomingShare', () async {
    final services = MobilePlatformServices(SfmPlatform.ios, fakeMobileComponents());
    final batch = await services.incomingShares.first;
    expect(batch.map(shareItemOf).toList(), [const ShareText('hello')]);
  });

  test('folders, save as and reveal are not offered', () async {
    final services = MobilePlatformServices(SfmPlatform.android, fakeMobileComponents());
    expect(await services.pickFolder(), isNull);
    expect(await services.pickSaveLocation('a.pdf'), isNull);
    await expectLater(services.revealInFileManager('/data/a.pdf'), throwsUnsupportedError);
  });

  test('the microphone answer comes from the native side', () async {
    final services = MobilePlatformServices(SfmPlatform.android, fakeMobileComponents());
    expect(await services.ensureMicrophonePermission(), isFalse);
    expect(calls.single.method, 'requestMicrophone');
  });

  test('an upload goes to the engine with the upload URL as its only credential', () async {
    final components = fakeMobileComponents();
    final services = MobilePlatformServices(SfmPlatform.android, components);
    await services.backgroundTransfers.enqueueUpload(
      UploadTask(
        id: 'u1',
        localPath: '/data/a.bin',
        uploadUrl: Uri.parse('https://sfm.example/v1/uploads/abc'),
        size: 10,
        offset: 0,
        displayName: 'a.bin',
      ),
    );
    final engine = components.transfers.engine as FakeTransferEngine;
    expect(engine.uploads.single.url, Uri.parse('https://sfm.example/v1/uploads/abc'));
    // Asked before the first transfer: Android shows no progress notification without it.
    expect((components.notifier.backend as FakeNotificationBackend).asked, 1);
  });

  test('notify shows the notification with its stable id', () async {
    final components = fakeMobileComponents();
    final services = MobilePlatformServices(SfmPlatform.ios, components);
    await services.notify(
      SfmNotification(id: 'upload:abc', title: 'Upload finished', body: 'a.pdf'),
    );
    final backend = components.notifier.backend as FakeNotificationBackend;
    expect(backend.shown, [(2018814934, 'Upload finished', 'a.pdf')]);
  });

  test('picks that are copies say so, and the notification permission comes first', () async {
    final dir = Directory.systemTemp.createTempSync('sfm-mobile-');
    addTearDown(() => dir.deleteSync(recursive: true));
    final file = File('${dir.path}/a.pdf')..writeAsStringSync('12345');
    final base = fakeMobileComponents(pickers: FilePickers(openFiles: () async => [file.path]));
    final components = MobileComponents(
      channel: base.channel,
      pickers: base.pickers,
      transfers: base.transfers,
      notifier: base.notifier,
      opener: base.opener,
      picksAreCopies: true,
    );
    final services = MobilePlatformServices(SfmPlatform.android, components);
    expect((await services.pickFiles()).single.temporary, isTrue);
    expect(
      (await MobilePlatformServices(SfmPlatform.ios, base).pickFiles()).single.temporary,
      isFalse,
    );
    final backend = components.notifier.backend as FakeNotificationBackend;
    final engine = components.transfers.engine as FakeTransferEngine;
    services.backgroundTransfers.updates.listen((_) {});
    expect((backend.asked, engine.started), (0, 1));
    await services.backgroundTransfers.enqueueDownload(
      DownloadTask(
        id: 'd1',
        url: Uri.parse('https://sfm.example/c?t=x'),
        destinationPath: '/data/a.bin',
        displayName: 'a.bin',
      ),
    );
    expect(backend.asked, 1);
    expect(engine.downloads.single.taskId, startsWith('d1.'));
    await services.backgroundTransfers.cancel('d1');
    expect(engine.cancelled, [engine.downloads.single.taskId]);
  });

  test('a first drain that fails stays quiet', () async {
    messenger.setMockMethodCallHandler(channel, (call) async => throw PlatformException(code: 'x'));
    final services = MobilePlatformServices(SfmPlatform.android, fakeMobileComponents());
    services.incomingShares.listen((_) {});
    await settle();
  });

  test('smokeDownload returns the final update of its download', () async {
    final components = fakeMobileComponents();
    final services = MobilePlatformServices(SfmPlatform.android, components);
    final engine = components.transfers.engine as FakeTransferEngine;
    final result = smokeDownload(
      services,
      url: Uri.parse('https://sfm.example/c?t=x'),
      destinationPath: '/data/smoke.bin',
    );
    await settle();
    final download = engine.downloads.single;
    expect((download.destinationPath, download.displayName), ('/data/smoke.bin', 'smoke.bin'));
    // Another transfer that ends meanwhile is not the smoke's.
    await services.backgroundTransfers.enqueueDownload(
      DownloadTask(
        id: 'other',
        url: Uri.parse('https://sfm.example/c?t=y'),
        destinationPath: '/data/other.bin',
        displayName: 'other.bin',
      ),
    );
    final other = engine.downloads.last;
    engine.emit(
      EngineStatus('other', other.metaData, state: EngineState.complete, httpStatus: 200),
    );
    engine
      ..emit(EngineProgress(download.taskId, download.metaData, fraction: 0.5, expectedBytes: 8))
      ..emit(
        EngineStatus(
          download.taskId,
          download.metaData,
          state: EngineState.complete,
          httpStatus: 200,
        ),
      );
    final last = await result;
    // The engine's task is the job's id and its generation.
    final job = download.taskId.substring(0, download.taskId.lastIndexOf('.'));
    expect((last.id, last.phase, last.bytesDone), (job, TransferPhase.completed, 8));
  });

  test('smokeDownload returns a failure too', () async {
    final components = fakeMobileComponents();
    final services = MobilePlatformServices(SfmPlatform.android, components);
    final engine = components.transfers.engine as FakeTransferEngine;
    final result = smokeDownload(
      services,
      url: Uri.parse('https://sfm.example/c?t=x'),
      destinationPath: '/data/smoke.bin',
    );
    await settle();
    final download = engine.downloads.single;
    engine.emit(
      EngineStatus(download.taskId, download.metaData, state: EngineState.failed, httpStatus: 403),
    );
    expect((await result).errorCode, 'download_unauthorized');
  });

  test('a file shared on the phone is a copy, deleted after its upload', () async {
    messenger.setMockMethodCallHandler(channel, (call) async {
      return switch (call.method) {
        'drainShares' => [
          {
            'id': 'b2',
            'items': [
              {
                'kind': 'file',
                'path': '/cache/share-inbox/b2/0/a.pdf',
                'name': 'a.pdf',
                'mime': 'application/pdf',
                'size': 5,
                'modified_ms': 0,
              },
            ],
          },
        ],
        _ => null,
      };
    });
    final services = MobilePlatformServices(SfmPlatform.android, fakeMobileComponents());
    final batch = await services.incomingShares.first;
    expect((batch.single as IncomingFile).file.temporary, isTrue);
  });
}
