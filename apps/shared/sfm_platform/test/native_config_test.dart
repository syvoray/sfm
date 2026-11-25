// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:path/path.dart' as p;
import 'package:sfm_platform/testing.dart';

void main() {
  late Directory dir;
  setUp(() => dir = Directory.systemTemp.createTempSync('sfm-config-'));
  tearDown(() => dir.deleteSync(recursive: true));

  String write(String name, String content) =>
      (File(p.join(dir.path, name))..writeAsStringSync(content)).path;

  test('readPlist reads nested dictionaries, arrays and scalars', () {
    final path = write('Info.plist', '''
<?xml version="1.0" encoding="UTF-8"?>
<!-- SPDX-License-Identifier: Apache-2.0 -->
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>NSAppTransportSecurity</key>
  <dict>
    <key>NSAllowsLocalNetworking</key>
    <true/>
  </dict>
  <key>Groups</key>
  <array><string>group.com.syvoray.sfm</string></array>
  <key>Count</key>
  <integer>50</integer>
  <key>Off</key>
  <false/>
</dict>
</plist>
''');
    expect(readPlist(path), {
      'NSAppTransportSecurity': {'NSAllowsLocalNetworking': true},
      'Groups': ['group.com.syvoray.sfm'],
      'Count': 50,
      'Off': false,
    });
  });

  test('readStrings reads keys and escaped values and skips comments', () {
    final path = write('InfoPlist.strings', '''
/* SPDX-License-Identifier: Apache-2.0 */
// a line comment
"NSMicrophoneUsageDescription" = "SFM records \\"voice notes\\".";
"menu.file" = "Arquivo";
''');
    expect(readStrings(path), {
      'NSMicrophoneUsageDescription': 'SFM records "voice notes".',
      'menu.file': 'Arquivo',
    });
  });

  test('readPlist reads reals, dates and data as the property list writes them', () {
    final path = write('Other.plist', '''
<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0">
<dict>
  <key>Scale</key>
  <real>1.5</real>
  <key>When</key>
  <date>2026-11-22T12:00:00Z</date>
  <key>Blob</key>
  <data>AAEC</data>
</dict>
</plist>
''');
    expect(readPlist(path), {'Scale': 1.5, 'When': '2026-11-22T12:00:00Z', 'Blob': 'AAEC'});
  });

  test('readStrings turns an escaped newline into one', () {
    final path = write('Localizable.strings', r'"two.lines" = "first\nsecond";');
    expect(readStrings(path), {'two.lines': 'first\nsecond'});
  });
}
