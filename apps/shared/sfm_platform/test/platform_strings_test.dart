// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:ui';

import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_platform/sfm_platform.dart';

void main() {
  test('Portuguese for any pt locale, English otherwise', () {
    expect(platformStrings(const Locale('pt', 'BR')).notificationOpen, 'Abrir');
    expect(platformStrings(const Locale('pt')).transferUploading('a.pdf'), 'Enviando a.pdf');
    expect(platformStrings(const Locale('de')).notificationOpen, 'Open');
  });

  test('transfer texts carry the plugin token for the file name', () {
    final texts = transferTexts(platformStrings(const Locale('en')));
    expect(texts.uploading, 'Uploading {displayName}');
    expect(texts.downloading, 'Downloading {displayName}');
    expect(texts.finished, '{displayName} finished');
    expect(texts.failed, '{displayName} failed');
  });

  test('the system locale is the default', () {
    final system = platformStrings(PlatformDispatcher.instance.locale);
    expect(platformStrings().notificationOpen, system.notificationOpen);
  });
}
