// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_core/platform.dart';
import 'package:sfm_platform/sfm_platform.dart';
import 'package:sfm_platform/testing.dart';

void main() {
  test(
    'an unanswered notification prompt holds the first transfer back only for a while',
    () async {
      final prompt = Completer<bool>();
      final backend = FakeNotificationBackend(answer: prompt.future);
      final base = fakeMobileComponents();
      final engine = base.transfers.engine as FakeTransferEngine;
      final transfers = CoreBackgroundTransfers(
        base.transfers,
        LocalNotifier(backend: backend),
        permissionWait: const Duration(milliseconds: 200),
      );

      final enqueued = transfers.enqueueDownload(
        DownloadTask(
          id: 'd1',
          url: Uri.parse('http://192.168.1.20:8080/f/1'),
          destinationPath: '/data/a.bin',
          displayName: 'a.bin',
        ),
      );
      await Future<void>.delayed(const Duration(milliseconds: 50));
      expect(backend.asked, 1);
      expect(engine.downloads, isEmpty);

      await enqueued;
      expect(engine.downloads.single.taskId, startsWith('d1.'));
      prompt.complete(true);
    },
  );

  test('a notification prompt that fails holds no transfer back', () async {
    final base = fakeMobileComponents();
    final engine = base.transfers.engine as FakeTransferEngine;
    final transfers = CoreBackgroundTransfers(
      base.transfers,
      LocalNotifier(backend: _FailingBackend()),
    );
    DownloadTask task(String id) => DownloadTask(
      id: id,
      url: Uri.parse('http://192.168.1.20:8080/f/$id'),
      destinationPath: '/data/$id.bin',
      displayName: '$id.bin',
    );
    await transfers.enqueueDownload(task('d1'));
    await transfers.enqueueDownload(task('d2'));
    expect(engine.downloads, hasLength(2));
  });
}

/// What flutter_local_notifications does on Android when a request is already open, or when no
/// activity is attached yet.
class _FailingBackend implements NotificationBackend {
  @override
  Future<void> initialize() async => throw Exception('permissionRequestInProgress');

  @override
  Future<bool> requestPermission() async => true;

  @override
  Future<void> show(int id, String title, String body) async {}
}
