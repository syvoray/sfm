// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:file_selector_platform_interface/file_selector_platform_interface.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_core/platform.dart';
import 'package:sfm_platform/testing.dart';
import 'package:sfm_windows/windows_platform_services.dart';

void main() {
  test('constructing the live services needs no binding', () {
    expect(WindowsPlatformServices.new, returnsNormally);
  });

  test('Windows takes drops and folders and reveals in Explorer', () {
    final services = WindowsPlatformServices(
      components: fakeDesktopComponents(SfmPlatform.windows),
    );
    final c = services.capabilities;
    expect(services.platform, SfmPlatform.windows);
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
    final services = WindowsPlatformServices(
      components: fakeDesktopComponents(SfmPlatform.windows, revealer: revealer),
    );
    await services.revealInFileManager('/tmp/report.pdf');
    expect(revealer.revealed, ['/tmp/report.pdf']);
  });

  test('the live services reveal in Explorer through the native channel', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    const channel = MethodChannel('com.syvoray.sfm/native');
    final messenger = TestDefaultBinaryMessengerBinding.instance.defaultBinaryMessenger;
    final calls = <MethodCall>[];
    messenger.setMockMethodCallHandler(channel, (call) async {
      calls.add(call);
      return true;
    });
    addTearDown(() => messenger.setMockMethodCallHandler(channel, null));
    final dir = Directory.systemTemp.createTempSync('sfm-windows-reveal-');
    addTearDown(() => dir.deleteSync(recursive: true));
    final file = File('${dir.path}/a.txt')..writeAsStringSync('a');

    await WindowsPlatformServices().revealInFileManager(file.path);

    expect(calls.single.method, 'reveal');
    expect(calls.single.arguments, {'path': file.path});
  });

  test('Ctrl+O on the live services opens the file picker', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    final original = FileSelectorPlatform.instance;
    addTearDown(() => FileSelectorPlatform.instance = original);
    final picker = _CountingFileSelector();
    FileSelectorPlatform.instance = picker;
    final subscription = WindowsPlatformServices().incomingShares.listen((_) {});
    addTearDown(subscription.cancel);

    await simulateKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await simulateKeyDownEvent(LogicalKeyboardKey.keyO);
    await simulateKeyUpEvent(LogicalKeyboardKey.keyO);
    await simulateKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await Future<void>.delayed(Duration.zero);

    expect(picker.opened, 1);
  });
}

/// file_selector's platform side, counting the multi-file picks the user cancels.
class _CountingFileSelector extends FileSelectorPlatform {
  var opened = 0;

  @override
  Future<List<XFile>> openFiles({
    List<XTypeGroup>? acceptedTypeGroups,
    String? initialDirectory,
    String? confirmButtonText,
  }) async {
    opened++;
    return const [];
  }
}
