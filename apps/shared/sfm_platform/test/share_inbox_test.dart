// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_platform/sfm_platform.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
  const channel = MethodChannel(nativeChannelName);
  late List<Object?> answers; // what each drainShares call returns, in order
  late int drains;

  Map<String, Object?> textBatch(String id, String text) => {
    'id': id,
    'items': [
      {'kind': 'text', 'text': text},
    ],
  };

  setUp(() {
    answers = [];
    drains = 0;
    messenger.setMockMethodCallHandler(channel, (call) async {
      if (call.method != 'drainShares') return null;
      drains++;
      return answers.isEmpty ? <Object?>[] : answers.removeAt(0);
    });
  });
  tearDown(() => messenger.setMockMethodCallHandler(channel, null));

  Future<void> nativeSaysAvailable() => messenger.handlePlatformMessage(
    nativeChannelName,
    const StandardMethodCodec().encodeMethodCall(const MethodCall('sharesAvailable')),
    (_) {},
  );

  Future<void> settle() async {
    for (var i = 0; i < 20; i++) {
      await Future<void>.delayed(Duration.zero);
    }
  }

  test('shares that arrived before start() are delivered once', () async {
    // The app was opened by a share: the native side already holds batch b1.
    answers.add([textBatch('b1', 'hello')]);
    final inbox = ShareInbox(SfmNativeChannel());
    final received = <List<ShareItem>>[];
    inbox.batches.listen(received.add);

    await inbox.start();
    await settle();
    await nativeSaysAvailable(); // a late nudge for the same batch
    answers.add([textBatch('b1', 'hello')]); // and a native side that repeats it
    await nativeSaysAvailable();
    await settle();

    expect(received, [
      [const ShareText('hello')],
    ]);
    expect(drains, 3);
  });

  test('batches wait for the first listener', () async {
    answers.add([textBatch('b1', 'first'), textBatch('b2', 'second')]);
    final inbox = ShareInbox(SfmNativeChannel());
    await inbox.start();
    await settle();

    final received = <List<ShareItem>>[];
    inbox.batches.listen(received.add);
    await settle();

    expect(received, [
      [const ShareText('first')],
      [const ShareText('second')],
    ]);
  });

  test('file and text items are decoded and malformed ones skipped', () {
    final items = shareItemsFromBatch({
      'id': 'b1',
      'items': [
        {
          'kind': 'file',
          'path': '/c/IMG_0001.JPG',
          'name': 'IMG_0001.JPG',
          'mime': 'image/jpeg',
          'size': 7,
          'modified_ms': 1700000000000,
        },
        {'kind': 'file', 'name': 'no-path.txt'},
        {'kind': 'text', 'text': 'see page 3'},
        {'kind': 'video'},
      ],
    });
    expect(items, [
      ShareFile(
        LocalFile(
          path: '/c/IMG_0001.JPG',
          name: 'IMG_0001.JPG',
          size: 7,
          modified: DateTime.fromMillisecondsSinceEpoch(1700000000000, isUtc: true),
          mimeType: 'image/jpeg',
        ),
      ),
      const ShareText('see page 3'),
    ]);
  });

  test('an empty MIME type becomes null', () {
    final items = shareItemsFromBatch({
      'id': 'b1',
      'items': [
        {'kind': 'file', 'path': '/c/a', 'name': 'a', 'mime': '', 'size': 1, 'modified_ms': 0},
      ],
    });
    expect((items.single as ShareFile).file.mimeType, isNull);
  });

  test('a batch without a valid item is not delivered, and start drains once', () async {
    answers.add([
      {
        'id': 'b0',
        'items': [
          {'kind': 'video'},
        ],
      },
      textBatch('b1', 'x'),
    ]);
    final inbox = ShareInbox(SfmNativeChannel());
    final received = <List<ShareItem>>[];
    inbox.batches.listen(received.add);
    await Future.wait([inbox.start(), inbox.start()]);
    await settle();
    expect(received, [
      [const ShareText('x')],
    ]);
    expect(drains, 1);
  });

  test('a drain that fails on a nudge leaves the batch for the next one', () async {
    var failing = true;
    messenger.setMockMethodCallHandler(channel, (call) async {
      if (call.method != 'drainShares') return null;
      drains++;
      if (drains == 2 && failing) {
        failing = false;
        throw PlatformException(code: 'busy');
      }
      return drains == 3 ? [textBatch('b9', 'late')] : <Object?>[];
    });
    final inbox = ShareInbox(SfmNativeChannel());
    final received = <List<ShareItem>>[];
    inbox.batches.listen(received.add);
    await inbox.start();
    await nativeSaysAvailable(); // fails quietly
    await settle();
    await nativeSaysAvailable();
    await settle();
    expect(received, [
      [const ShareText('late')],
    ]);
  });
}
