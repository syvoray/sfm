// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_platform/testing.dart';

void main() {
  test('macos runs outside the App Sandbox, with the microphone of the hardened runtime', () {
    for (final name in ['DebugProfile', 'Release']) {
      final entitlements = readPlist('macos/Runner/$name.entitlements');
      // In the sandbox, a file the user chose stays readable for the session only: its unfinished
      // transfer could not resume at the next start without security-scoped bookmarks.
      expect(entitlements.containsKey('com.apple.security.app-sandbox'), isFalse, reason: name);
      // The hardened runtime, which notarization requires, opens the microphone only with this.
      expect(entitlements['com.apple.security.device.audio-input'], isTrue, reason: name);
      // Keychain sharing needs a provisioning profile and would tie the app to one Mac.
      expect(entitlements.containsKey('keychain-access-groups'), isFalse, reason: name);
    }
    // Sandbox keys would do nothing outside it; JIT is for debug builds only.
    expect(readPlist('macos/Runner/Release.entitlements').keys.toSet(), {
      'com.apple.security.device.audio-input',
    });
  });

  test('macos Info.plist allows local networking and explains the prompts', () {
    final info = readPlist('macos/Runner/Info.plist');
    final ats = info['NSAppTransportSecurity']! as Map<String, Object?>;
    expect(ats['NSAllowsLocalNetworking'], isTrue);
    expect((ats['NSExceptionDomains']! as Map<String, Object?>).keys.toSet(), {
      'lan',
      'home.arpa',
      'internal',
    });
    expect(info['NSLocalNetworkUsageDescription'], isNotEmpty);
    expect(info['NSMicrophoneUsageDescription'], isNotEmpty);
    expect(info['CFBundleLocalizations'], ['en', 'pt-BR']);
  });

  test('the app is SFM.app with id com.syvoray.sfm', () {
    final appInfo = File('macos/Runner/Configs/AppInfo.xcconfig').readAsLinesSync();
    expect(
      appInfo,
      containsAll(['PRODUCT_NAME = SFM', 'PRODUCT_BUNDLE_IDENTIFIER = com.syvoray.sfm']),
    );
  });

  test('menu and permission texts are translated', () {
    for (final (file, keys) in [
      (
        'Localizable.strings',
        {'menu.file', 'menu.upload_files', 'menu.upload_folder', 'menu.close_window'},
      ),
      ('InfoPlist.strings', {'NSMicrophoneUsageDescription', 'NSLocalNetworkUsageDescription'}),
    ]) {
      final en = readStrings('macos/Runner/en.lproj/$file');
      final pt = readStrings('macos/Runner/pt-BR.lproj/$file');
      expect(en.keys.toSet(), keys, reason: file);
      expect(pt.keys.toSet(), keys, reason: file);
      for (final key in keys) {
        expect(pt[key], isNot(en[key]), reason: '$file: $key');
      }
    }
  });
}
