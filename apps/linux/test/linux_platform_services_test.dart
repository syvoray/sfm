// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:file_selector_platform_interface/file_selector_platform_interface.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_core/platform.dart';
import 'package:sfm_linux/linux_platform_services.dart';
import 'package:sfm_platform/testing.dart';

void main() {
  test('constructing the live services needs no binding', () {
    expect(LinuxPlatformServices.new, returnsNormally);
  });

  test('Linux takes drops and folders and reveals in the file manager', () {
    final services = LinuxPlatformServices(components: fakeDesktopComponents(SfmPlatform.linux));
    final c = services.capabilities;
    expect(services.platform, SfmPlatform.linux);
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
    final services = LinuxPlatformServices(
      components: fakeDesktopComponents(SfmPlatform.linux, revealer: revealer),
    );
    await services.revealInFileManager('/tmp/report.pdf');
    expect(revealer.revealed, ['/tmp/report.pdf']);
  });

  test('Ctrl+O on the live services opens the file picker', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    final original = FileSelectorPlatform.instance;
    addTearDown(() => FileSelectorPlatform.instance = original);
    final picker = _CountingFileSelector();
    FileSelectorPlatform.instance = picker;
    final subscription = LinuxPlatformServices().incomingShares.listen((_) {});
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
