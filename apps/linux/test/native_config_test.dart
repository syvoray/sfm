// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_platform/testing.dart';

Map<String, String> _desktopEntry(String path) => {
  for (final line in File(path).readAsLinesSync())
    if (line.contains('=') && !line.startsWith('#'))
      line.substring(0, line.indexOf('=')): line.substring(line.indexOf('=') + 1),
};

void main() {
  test('the binary is sfm and the application id com.syvoray.sfm', () {
    final cmake = File('linux/CMakeLists.txt').readAsStringSync();
    expect(cmake, contains('set(BINARY_NAME "sfm")'));
    expect(cmake, contains('set(APPLICATION_ID "com.syvoray.sfm")'));
  });

  test('the runner accepts dropped files and remembers the window', () {
    final runner = File('linux/runner/CMakeLists.txt').readAsStringSync();
    expect(runner, contains('"dropped_uris.cc"'));
    expect(runner, contains('"window_state.cc"'));
    final app = File('linux/runner/my_application.cc').readAsStringSync();
    expect(app, contains('sfm_window_state_attach(window)'));
    expect(app, contains('sfm_accept_file_drops('));
    expect(app, contains('"com.syvoray.sfm/native"'));
  });

  test('the desktop entry launches sfm with the matching icon and window class', () {
    final entry = _desktopEntry('linux/packaging/com.syvoray.sfm.desktop');
    expect(entry['Name'], 'SFM');
    expect(entry['Exec'], 'sfm');
    expect(entry['Icon'], 'com.syvoray.sfm');
    expect(entry['StartupWMClass'], 'com.syvoray.sfm');
    expect(entry['Comment[pt_BR]'], isNotEmpty);
  });

  test('the AppStream metadata names the same application', () {
    final component = readXml('linux/packaging/com.syvoray.sfm.metainfo.xml').rootElement;
    expect(component.getElement('id')!.innerText, 'com.syvoray.sfm');
    expect(component.getElement('project_license')!.innerText, 'Apache-2.0');
    expect(component.getElement('launchable')!.innerText, 'com.syvoray.sfm.desktop');
  });
}
