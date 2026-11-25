// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';

import 'support.dart';

void main() {
  late CoreHarness h;
  setUp(() async => h = await CoreHarness.create());
  tearDown(() => h.dispose());

  test('defaults, then changes that survive a restart', () async {
    final first = h.container();
    expect(await first.read(settingsControllerProvider.future), const SfmSettings());
    await first.read(settingsControllerProvider.notifier).setThemeMode(SfmThemeMode.dark);
    await first.read(settingsControllerProvider.notifier).setLocaleTag('pt');
    first.dispose();
    expect(
      await h.container().read(settingsControllerProvider.future),
      const SfmSettings(themeMode: SfmThemeMode.dark, localeTag: 'pt'),
    );
  });

  test('the downloads limit reaches the cache', () async {
    final c = h.container();
    await c.read(settingsControllerProvider.future);
    await c.read(settingsControllerProvider.notifier).setDownloadsLimit(5);
    expect(h.cache.downloadsLimit, 5);
  });

  test('the secure token store keeps tokens per server', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    FlutterSecureStorage.setMockInitialValues({});
    final tokens = AuthTokens(
      accessToken: 'a',
      refreshToken: 'r',
      accessExpiresAt: DateTime.utc(2026, 11, 22, 12, 15),
    );
    await SecureTokenStore('s1').write(tokens);
    expect(await SecureTokenStore('s1').read(), tokens);
    expect(await SecureTokenStore('s2').read(), isNull);
    await SecureTokenStore('s1').clear();
    expect(await SecureTokenStore('s1').read(), isNull);
  });

  test('the stored downloads limit reaches the cache at start', () async {
    final first = h.container();
    await first.read(settingsControllerProvider.future);
    await first.read(settingsControllerProvider.notifier).setDownloadsLimit(7);
    first.dispose();
    await h.cache.setDownloadsLimit(defaultDownloadsLimit); // as a new process opens it
    expect((await h.container().read(settingsControllerProvider.future)).downloadsLimit, 7);
    expect(h.cache.downloadsLimit, 7);
    final c = h.container();
    await c.read(settingsControllerProvider.notifier).setLocaleTag(null);
    expect((await c.read(settingsControllerProvider.future)).localeTag, isNull);
    expect(await h.cache.setting('settings.locale'), '');
  });

  test('an unreadable token entry reads as signed out', () async {
    TestWidgetsFlutterBinding.ensureInitialized();
    FlutterSecureStorage.setMockInitialValues({'sfm.tokens.s1': 'not json'});
    expect(await SecureTokenStore('s1').read(), isNull);
  });
}
