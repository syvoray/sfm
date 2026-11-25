// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_platform/testing.dart';

const _android = 'http://schemas.android.com/apk/res/android';

void main() {
  final manifest = readXml('android/app/src/main/AndroidManifest.xml').rootElement;
  final application = manifest.getElement('application')!;
  String? attr(XmlElement e, String name) => e.getAttribute(name, namespaceUri: _android);

  test('android manifest permits cleartext traffic', () {
    expect(attr(application, 'networkSecurityConfig'), '@xml/network_security_config');
    final base = readXml('android/app/src/main/res/xml/network_security_config.xml').rootElement
        .getElement('base-config')!;
    expect(base.getAttribute('cleartextTrafficPermitted'), 'true');
    expect(base.findAllElements('certificates').map((c) => c.getAttribute('src')), ['system']);
  });

  test('android manifest declares the permissions the app uses', () {
    final permissions = manifest
        .findElements('uses-permission')
        .map((e) => attr(e, 'name'))
        .toSet();
    expect(
      permissions,
      containsAll(<String>[
        'android.permission.INTERNET',
        'android.permission.RECORD_AUDIO',
        'android.permission.POST_NOTIFICATIONS',
        'android.permission.RUN_USER_INITIATED_JOBS',
        'android.permission.FOREGROUND_SERVICE',
        'android.permission.FOREGROUND_SERVICE_DATA_SYNC',
      ]),
    );
  });

  test('MainActivity receives files and text shared from other apps', () {
    final activity = application
        .findElements('activity')
        .singleWhere((a) => attr(a, 'name') == '.MainActivity');
    expect(attr(activity, 'launchMode'), 'singleTop');
    final filters = activity
        .findElements('intent-filter')
        .map(
          (f) => [
            ...f.findElements('action').map((a) => attr(a, 'name')),
            ...f.findElements('category').map((c) => attr(c, 'name')),
            ...f.findElements('data').map((d) => attr(d, 'mimeType')),
          ].join(' '),
        );
    expect(
      filters,
      containsAll([
        'android.intent.action.SEND android.intent.category.DEFAULT */*',
        'android.intent.action.SEND_MULTIPLE android.intent.category.DEFAULT */*',
      ]),
    );
  });

  test('nothing leaves the device, neither in a backup nor in a transfer to a new device', () {
    expect(attr(application, 'allowBackup'), 'false');
    // Android 12 and later copy app data to a new device despite allowBackup="false"; the
    // tokens there would be encrypted with a key that stays in this device's keystore.
    expect(attr(application, 'dataExtractionRules'), '@xml/data_extraction_rules');
    final rules = readXml('android/app/src/main/res/xml/data_extraction_rules.xml').rootElement;
    for (final section in ['cloud-backup', 'device-transfer']) {
      final element = rules.getElement(section)!;
      expect(element.findElements('include'), isEmpty, reason: section);
      expect(
        element
            .findElements('exclude')
            .where((e) => e.getAttribute('path') == '.')
            .map((e) => e.getAttribute('domain'))
            .toSet(),
        {'root', 'file', 'database', 'sharedpref', 'external'},
        reason: section,
      );
    }
  });

  test('WorkManager may run long transfers as a data sync foreground service', () {
    final service = application
        .findElements('service')
        .singleWhere(
          (s) => attr(s, 'name') == 'androidx.work.impl.foreground.SystemForegroundService',
        );
    expect(attr(service, 'foregroundServiceType'), 'dataSync');
  });

  test(
    'the app is SFM, with id com.syvoray.sfm, signed for release only from SFM_ANDROID_* variables',
    () {
      expect(attr(application, 'label'), 'SFM');
      final gradle = File('android/app/build.gradle.kts').readAsStringSync();
      expect(gradle, contains('applicationId = "com.syvoray.sfm"'));
      expect(gradle, contains('System.getenv("SFM_ANDROID_KEYSTORE_PATH")'));
      expect(gradle, isNot(contains(RegExp(r'(store|key)Password\s*=\s*"'))));
    },
  );
}
