// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:dio/dio.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_riverpod/misc.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/testing.dart';

/// A fake server, a cache and token stores shared by every container a test makes, like the
/// files and keychain of one device across app restarts.
class CoreHarness {
  CoreHarness._(this.server, this.dir, this.cache);
  static Future<CoreHarness> create() async {
    final dir = await Directory.systemTemp.createTemp('sfm-core');
    final server = SfmFakeServer();
    return CoreHarness._(server, dir, MemoryLocalCache(downloadsDir: dir, now: () => server.now));
  }

  final SfmFakeServer server;
  final Directory dir;
  final MemoryLocalCache cache;
  final Map<String, MemoryTokenStore> tokens = {};
  final FakePlatformServices platform = FakePlatformServices();
  HttpClientAdapter? adapter; // defaults to server.adapter()

  ProviderContainer container({List<Override> extra = const []}) => ProviderContainer.test(
    retry: (_, _) => null,
    overrides: [
      ...extra,
      localCacheProvider.overrideWithValue(cache),
      apiAdapterProvider.overrideWithValue(adapter ?? server.adapter()),
      tokenStoreFactoryProvider.overrideWithValue(
        (id) => tokens.putIfAbsent(id, MemoryTokenStore.new),
      ),
      platformServicesProvider.overrideWithValue(platform),
      clockProvider.overrideWithValue(() => server.now),
    ],
  );

  Future<void> dispose() async {
    await server.close();
    await dir.delete(recursive: true);
  }
}

final nas = Uri.parse('http://nas.local:8080');

/// Connects and signs in as the seeded admin.
Future<void> signedIn(ProviderContainer c) async {
  await c.read(sessionControllerProvider.future);
  await c.read(sessionControllerProvider.notifier).connect(nas);
  await c
      .read(sessionControllerProvider.notifier)
      .signIn(email: 'admin@example.com', password: SfmFakeServer.defaultPassword);
}

/// Polls until condition holds, failing after two seconds.
Future<void> until(bool Function() condition) async {
  for (var i = 0; i < 400; i++) {
    if (condition()) {
      return;
    }
    await Future<void>.delayed(const Duration(milliseconds: 5));
  }
  fail('condition not met within 2 s');
}
