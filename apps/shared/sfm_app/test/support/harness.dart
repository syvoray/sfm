// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:dio/dio.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_riverpod/misc.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_app/sfm_app.dart';
import 'package:sfm_app/src/router.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_core/testing.dart';

/// Every server feature P09 uses.
const aiFeatures = ['files', 'ai', 'ingestion', 'search', 'ask'];

/// The whole app over the fake server, the in-memory cache and fake platform services.
class AppHarness {
  AppHarness._(this.server, this.cache, this.dir, this.baseUrl);

  /// Creates the harness; with signedIn, seeds the account and signs it in. Both inside runAsync:
  /// the files are real I/O, and Dio runs its interceptors in Future(...), a timer that the
  /// test's fake clock would never fire.
  static Future<AppHarness> create(
    WidgetTester tester, {
    bool signedIn = true,
    bool admin = true,
    String baseUrl = 'http://nas.local:8080',
    List<String> features = const ['files'],
  }) async {
    final h = (await tester.runAsync(() async {
      final dir = await Directory.systemTemp.createTemp('sfm-app');
      final server = SfmFakeServer()..features = features;
      return AppHarness._(
        server,
        MemoryLocalCache(downloadsDir: dir, now: () => server.now),
        dir,
        Uri.parse(baseUrl),
      );
    }))!;
    addTearDown(
      () => tester.runAsync(() async {
        await h.server.close();
        await h.dir.delete(recursive: true);
      }),
    );
    if (signedIn) {
      await tester.runAsync(() => h._signIn(admin: admin));
    }
    return h;
  }

  /// An SfmApi signed in as the harness account (the same tokens the app uses).
  SfmApi api() => SfmApi(
    baseUrl: baseUrl,
    tokens: tokens['server-1']!,
    adapter: server.adapter(),
    now: () => server.now,
  );

  Future<void> _signIn({required bool admin}) async {
    final admin0 = server.seedAdmin();
    account = admin ? admin0 : server.seedUser(email: 'user@example.com');
    const serverId = 'server-1';
    await cache.saveServer(
      ServerRecord(
        id: serverId,
        baseUrl: baseUrl,
        name: baseUrl.host,
        lastUsedAt: server.now,
        current: true,
      ),
    );
    final api = SfmApi(
      baseUrl: baseUrl,
      tokens: tokens.putIfAbsent(serverId, MemoryTokenStore.new),
      adapter: server.adapter(),
    );
    await api.auth.login(
      email: account!.email,
      password: SfmFakeServer.defaultPassword,
      deviceName: 'test',
      platform: ApiPlatform.android,
    );
    api.close();
  }

  final SfmFakeServer server;
  final MemoryLocalCache cache;
  final Directory dir;
  final Uri baseUrl;
  final Map<String, MemoryTokenStore> tokens = {};
  final FakePlatformServices platform = FakePlatformServices();
  FakeAccount? account;
  bool liveEvents = false; // the event stream is empty unless a test asks for it
  HttpClientAdapter? adapter; // the fake server's own, unless a test wraps it

  List<Override> get overrides => [
    platformServicesProvider.overrideWithValue(platform),
    localCacheProvider.overrideWithValue(cache),
    apiAdapterProvider.overrideWithValue(adapter ?? server.adapter()),
    tokenStoreFactoryProvider.overrideWithValue(
      (id) => tokens.putIfAbsent(id, MemoryTokenStore.new),
    ),
    clockProvider.overrideWithValue(() => server.now),
    if (!liveEvents)
      eventStreamProvider.overrideWith((ref) => const Stream<SfmServerEvent>.empty()),
  ];

  Future<void> pump(
    WidgetTester tester, {
    String location = '/home',
    Size size = const Size(390, 844),
    List<Override> extra = const [],
  }) async {
    tester.view.physicalSize = size;
    tester.view.devicePixelRatio = 1;
    addTearDown(tester.view.reset);
    await tester.pumpWidget(
      ProviderScope(
        // Each harness is an app of its own: a second harness in the same test must not inherit
        // the first one's container (pumping at the same place would only update its overrides).
        key: ValueKey(this),
        retry: (_, _) => null,
        overrides: [...overrides, ...extra],
        child: const SfmApp(),
      ),
    );
    await tester.pumpAndSettle();
    tester.container().read(routerProvider).go(location);
    await tester.pumpAndSettle();
  }

  /// Pumps while work off the fake clock finishes (Dio decodes responses of 50 KB or more on an
  /// isolate; the cache makes download folders on disk; an upload reads its file's length), until
  /// [done] holds, moving the fake clock by [step] each time.
  Future<void> waitFor(
    WidgetTester tester,
    bool Function() done, {
    Duration step = const Duration(milliseconds: 100),
  }) async {
    for (var i = 0; i < 100 && !done(); i++) {
      await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 20)));
      await tester.pump(step);
    }
    if (!done()) {
      fail('waitFor: the condition never held'); // not a silent pass
    }
  }

  String locationOf(WidgetTester tester) =>
      tester.container().read(routerProvider).routerDelegate.currentConfiguration.uri.toString();
}
