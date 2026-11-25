// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_core/platform.dart';
import 'package:sfm_macos/macos_platform_services.dart';
import 'package:sfm_platform/testing.dart';

void main() {
  test('constructing the live services needs no binding', () {
    expect(MacosPlatformServices.new, returnsNormally);
  });

  test('macOS takes drops and folders and reveals in Finder', () {
    final services = MacosPlatformServices(components: fakeDesktopComponents(SfmPlatform.macos));
    final c = services.capabilities;
    expect(services.platform, SfmPlatform.macos);
    expect(
      (
        c.dragAndDrop,
        c.folderUpload,
        c.backgroundTransfers,
        c.shareIntake,
        c.revealInFileManager,
        c.saveAs,
      ),
      (true, true, false, false, true, true),
    );
  });

  test('the services use the components they are given', () async {
    final revealer = RecordingRevealer();
    final services = MacosPlatformServices(
      components: fakeDesktopComponents(SfmPlatform.macos, revealer: revealer),
    );
    await services.revealInFileManager('/tmp/report.pdf');
    expect(revealer.revealed, ['/tmp/report.pdf']);
  });

  test('the live services reveal in Finder through the native channel', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    const channel = MethodChannel('com.syvoray.sfm/native');
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    final calls = <MethodCall>[];
    messenger.setMockMethodCallHandler(channel, (call) async {
      calls.add(call);
      return true;
    });
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    final dir = Directory.systemTemp.createTempSync('sfm-macos-reveal-');
    addTearDown(() => dir.deleteSync(recursive: true));
    final file = File('${dir.path}/a.txt')..writeAsStringSync('a');

    await MacosPlatformServices().revealInFileManager(file.path);

    expect(calls.single.method, 'reveal');
    expect(calls.single.arguments, {'path': file.path});
  });
}
