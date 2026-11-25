// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_platform/sfm_platform.dart';
import 'package:sfm_platform/testing.dart';

void main() {
  test('notificationIdFor is stable and positive', () {
    expect(notificationIdFor('upload:abc'), 2018814934);
    expect(notificationIdFor('upload:abd'), 2069147791);
    expect(notificationIdFor(''), 18652613);
  });

  test('show initializes once, asks once and uses the stable id', () async {
    final backend = FakeNotificationBackend();
    final notifier = LocalNotifier(backend: backend);
    await notifier.show(
      const NotificationRequest(id: 'upload:abc', title: 'Upload finished', body: 'a.pdf'),
    );
    await notifier.show(
      const NotificationRequest(id: 'upload:abd', title: 'Upload failed', body: 'b.pdf'),
    );
    expect(backend.initialized, 1);
    expect(backend.asked, 1);
    expect(backend.shown, [
      (2018814934, 'Upload finished', 'a.pdf'),
      (2069147791, 'Upload failed', 'b.pdf'),
    ]);
  });

  test('nothing is shown when the user refused', () async {
    final backend = FakeNotificationBackend(allowed: false);
    final notifier = LocalNotifier(backend: backend);
    expect(await notifier.ensurePermission(), isFalse);
    await notifier.show(const NotificationRequest(id: 'x', title: 't', body: 'b'));
    expect(backend.shown, isEmpty);
    expect(backend.asked, 1);
  });

  test('a prompt that fails is a no, and is asked again next time', () async {
    final backend = _FlakyBackend();
    final notifier = LocalNotifier(backend: backend);
    expect(await notifier.ensurePermission(), isFalse);
    expect(await notifier.ensurePermission(), isTrue);
    expect(backend.asked, 2);
    expect(await notifier.ensurePermission(), isTrue);
    expect(backend.asked, 2, reason: 'an answer is kept for the process');
  });
}

/// Fails its first request, then allows.
class _FlakyBackend implements NotificationBackend {
  var asked = 0;

  @override
  Future<void> initialize() async {}

  @override
  Future<bool> requestPermission() async {
    if (++asked == 1) {
      throw Exception('permissionRequestInProgress');
    }
    return true;
  }

  @override
  Future<void> show(int id, String title, String body) async {}
}
