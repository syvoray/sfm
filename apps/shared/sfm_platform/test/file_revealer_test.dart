// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:path/path.dart' as p;
import 'package:sfm_platform/sfm_platform.dart';

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late Directory dir;
  late File file;
  setUp(() {
    dir = Directory.systemTemp.createTempSync('sfm-reveal-');
    file = File(p.join(dir.path, 'My Docs', 'a.pdf'))..createSync(recursive: true);
  });
  tearDown(() => dir.deleteSync(recursive: true));

  test('Linux reveal asks the file manager for the file URI', () async {
    final asked = <String>[];
    await LinuxRevealer(
      showItem: (uri) async => asked.add(uri),
      run: (_, _) async => fail('no fallback expected'),
    ).reveal(file.path);
    expect(asked, [Uri.file(file.path).toString()]);
    expect(asked.single, contains('My%20Docs'));
  });

  test('Linux reveal falls back to xdg-open on the folder', () async {
    final ran = <(String, List<String>)>[];
    await LinuxRevealer(
      showItem: (_) async => throw Exception('no file manager on the bus'),
      run: (exe, args) async {
        ran.add((exe, args));
        return ProcessResult(1, 0, '', '');
      },
    ).reveal(file.path);
    // A record compares its list by identity: one field at a time.
    expect(ran.single.$1, 'xdg-open');
    expect(ran.single.$2, [p.dirname(file.path)]);
  });

  test('a missing file is reported before anything runs', () async {
    final revealer = LinuxRevealer(
      showItem: (_) async => fail('must not run'),
      run: (_, _) async => fail('must not run'),
    );
    await expectLater(
      revealer.reveal(p.join(dir.path, 'gone.pdf')),
      throwsA(isA<FileOpenException>().having((e) => e.code, 'code', 'file_not_found')),
    );
  });

  test('a native refusal to reveal is reported', () async {
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    const channel = MethodChannel(nativeChannelName);
    messenger.setMockMethodCallHandler(channel, (call) async => false);
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    await expectLater(
      ChannelRevealer(SfmNativeChannel()).reveal(file.path),
      throwsA(isA<FileOpenException>().having((e) => e.code, 'code', 'reveal_failed')),
    );
  });

  test('a missing file is reported before the native side is asked', () async {
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    const channel = MethodChannel(nativeChannelName);
    var asked = 0;
    messenger.setMockMethodCallHandler(channel, (call) async {
      asked++;
      return true;
    });
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    await expectLater(
      ChannelRevealer(SfmNativeChannel()).reveal(p.join(dir.path, 'gone.pdf')),
      throwsA(isA<FileOpenException>().having((e) => e.code, 'code', 'file_not_found')),
    );
    expect(asked, 0);
    await ChannelRevealer(SfmNativeChannel()).reveal(file.path);
    expect(asked, 1);
  });

  test('a folder xdg-open cannot open is reported', () async {
    await expectLater(
      LinuxRevealer(
        showItem: (_) async => throw Exception('no file manager on the bus'),
        run: (_, _) async => ProcessResult(1, 4, '', 'no handler'),
      ).reveal(file.path),
      throwsA(isA<FileOpenException>().having((e) => e.code, 'code', 'reveal_failed')),
    );
  });
}
