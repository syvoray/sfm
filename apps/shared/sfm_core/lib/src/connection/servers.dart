// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../providers.dart';
import '../cache/local_cache.dart';
import '../ids.dart';
import '../models.dart';
import '../value.dart';

/// The servers this device knows.
class ServerConnectionState {
  const ServerConnectionState(this.servers);

  final List<ServerRecord> servers; // most recently used first

  ServerRecord? get current => servers.where((s) => s.current).firstOrNull;

  @override
  bool operator ==(Object other) =>
      other is ServerConnectionState && fieldsEqual({'s': other.servers}, {'s': servers});

  @override
  int get hashCode => fieldsHash({'s': servers});

  @override
  String toString() => describe('ServerConnectionState', {'servers': servers});
}

/// Adds, selects and forgets servers; the current one is what every other provider talks to.
class ServerConnectionController extends AsyncNotifier<ServerConnectionState> {
  @override
  Future<ServerConnectionState> build() async =>
      ServerConnectionState(await ref.watch(localCacheProvider).servers());

  /// Makes the server current. A record of the same instance at the same origin (scheme, host
  /// and port) is updated (same tokens), not duplicated. At another origin the server gets a new
  /// record and a new sign-in: server-info makes the instance id public, so any host can repeat
  /// it, and the tokens of a known server must never follow it there.
  Future<ServerRecord> add(Uri baseUrl, SfmServerInfo info) async {
    final cache = ref.read(localCacheProvider);
    final known = (await cache.servers())
        .where((s) => s.instanceId == info.instanceId && s.baseUrl.origin == baseUrl.origin)
        .firstOrNull;
    final now = ref.read(clockProvider)();
    final record =
        known?.copyWith(baseUrl: baseUrl, name: baseUrl.host, lastUsedAt: now, current: true) ??
        ServerRecord(
          id: newUuid(),
          baseUrl: baseUrl,
          name: baseUrl.host,
          instanceId: info.instanceId,
          lastUsedAt: now,
          current: true,
        );
    await cache.saveServer(record);
    state = AsyncData(ServerConnectionState(await cache.servers()));
    return record;
  }

  Future<void> select(String id) async {
    final cache = ref.read(localCacheProvider);
    final server = (await cache.servers()).where((s) => s.id == id).firstOrNull;
    if (server == null) {
      throw StateError('no server $id');
    }
    await cache.saveServer(server.copyWith(lastUsedAt: ref.read(clockProvider)(), current: true));
    state = AsyncData(ServerConnectionState(await cache.servers()));
  }

  /// Its tokens and cached data go too. Forgetting the current server leaves none current.
  Future<void> forget(String id) async {
    final cache = ref.read(localCacheProvider);
    await ref.read(tokenStoreFactoryProvider)(id).clear();
    await cache.removeServer(id);
    state = AsyncData(ServerConnectionState(await cache.servers()));
  }
}
