// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_platform/sfm_platform.dart';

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
        'requestMicrophone' => true,
        'reveal' => false,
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

  Future<void> fromNative(String method, [Object? arguments]) => messenger.handlePlatformMessage(
    nativeChannelName,
    const StandardMethodCodec().encodeMethodCall(MethodCall(method, arguments)),
    (_) {},
  );

  test('outgoing calls use the method names of the protocol', () async {
    final native = SfmNativeChannel();
    expect(await native.requestMicrophone(), isTrue);
    expect(await native.reveal('/data/a.pdf'), isFalse);
    expect(await native.drainShares(), [
      {
        'id': 'b1',
        'items': [
          {'kind': 'text', 'text': 'hello'},
        ],
      },
    ]);
    // A record compares its map by identity: names and arguments apart.
    expect(calls.map((c) => c.method), ['requestMicrophone', 'reveal', 'drainShares']);
    expect(calls.map((c) => c.arguments), [
      null,
      {'path': '/data/a.pdf'},
      null,
    ]);
  });

  test('calls from the native side reach the three streams', () async {
    final native = SfmNativeChannel();
    final drops = <List<String>>[];
    final commands = <String>[];
    var available = 0;
    native.drops.listen(drops.add);
    native.menuCommands.listen(commands.add);
    native.sharesAvailable.listen((_) => available++);

    await fromNative('filesDropped', {
      'paths': ['/data/a.pdf', '/data/Docs'],
    });
    await fromNative('menuCommand', {'command': 'upload_folder'});
    await fromNative('sharesAvailable');

    expect(drops, [
      ['/data/a.pdf', '/data/Docs'],
    ]);
    expect(commands, ['upload_folder']);
    expect(available, 1);
  });

  test('constructing the channel wrapper sends nothing', () {
    SfmNativeChannel();
    expect(calls, isEmpty);
  });

  test('each stream alone sets the handler, and a call before that is lost', () async {
    await fromNative('menuCommand', {'command': 'too_early'});
    final drops = <List<String>>[];
    SfmNativeChannel().drops.listen(drops.add);
    await fromNative('filesDropped', {
      'paths': ['/data/a.pdf', 3],
    });
    expect(drops, [
      ['/data/a.pdf'],
    ]);
    final commands = <String>[];
    SfmNativeChannel().menuCommands.listen(commands.add);
    await fromNative('menuCommand', {'command': 'upload_files'});
    expect(commands, ['upload_files']);
    var available = 0;
    SfmNativeChannel().sharesAvailable.listen((_) => available++);
    await fromNative('sharesAvailable');
    expect(available, 1);
  });
}
