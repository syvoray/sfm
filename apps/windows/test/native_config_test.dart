// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_platform/sfm_platform.dart';

void main() {
  test('the executable is sfm.exe and the product SFM', () {
    expect(File('windows/CMakeLists.txt').readAsStringSync(), contains('set(BINARY_NAME "sfm")'));
    final rc = File('windows/runner/Runner.rc').readAsStringSync();
    expect(rc, contains('VALUE "ProductName", "SFM"'));
    expect(rc, contains('VALUE "OriginalFilename", "sfm.exe"'));
  });

  test('the runner accepts dropped files and remembers its placement', () {
    final runner = File('windows/runner/CMakeLists.txt').readAsStringSync();
    for (final source in ['dropped_files.cpp', 'window_placement.cpp', 'shell_reveal.cpp']) {
      expect(runner, contains('"$source"'));
    }
    final window = File('windows/runner/flutter_window.cpp').readAsStringSync();
    expect(window, contains('DragAcceptFiles(GetHandle(), TRUE)'));
    expect(window, contains('case WM_DROPFILES:'));
    expect(window, contains('SaveWindowPlacement('));
    expect(File('windows/runner/main.cpp').readAsStringSync(), contains('RestoreWindowPlacement('));
  });

  // Whole lines: a value that only starts like the expected one must not pass.
  final pubspec = File('pubspec.yaml').readAsLinesSync().map((line) => line.trim()).toList();

  test('the MSIX may reach the local network and the microphone and owns the toast activator', () {
    expect(
      pubspec,
      containsAll([
        'identity_name: com.syvoray.sfm',
        'capabilities: internetClient,privateNetworkClientServer,microphone',
        'clsid: $windowsToastActivatorClsid',
      ]),
    );
  });

  test('videos play inside the app through video_player_win', () {
    expect(pubspec, contains('video_player_win: 3.3.2'));
  });
}
