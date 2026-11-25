// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:convert';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:sfm_api/sfm_api.dart';

import '../../providers.dart';
import '../ai_mapping.dart';
import '../ai_models.dart';
import '../repositories/fresh.dart';

/// Where the AI runs and whether each role works, for the origin badge and the screens that need
/// a role.
class AiStatusController extends AsyncNotifier<SfmAiStatus?> {
  ({SfmApi api, String serverId})? _server;

  /// The ai.status events applied so far, and the last one: a read that started before an event
  /// answers for an older state than it.
  int _events = 0;
  SfmAiStatus? _lastEvent;

  /// null without a current server or when server-info lacks "ai". Otherwise GET /v1/ai/status,
  /// kept in the cache entry "ai-status"; a transient SfmApiException with a cached copy gives the
  /// copy. Listens to eventStreamProvider: "ai.status" replaces the state (and the cache) with
  /// aiStatusFromEvent; SfmServerEvent.reconnected calls refresh().
  @override
  Future<SfmAiStatus?> build() async {
    // The connection first: an unlistened provider is paused in Riverpod 3, and an api that went
    // from null to set during this build would leave it waiting for a rebuild that never comes.
    final server = (await ref.watch(serverConnectionProvider.future)).current;
    final api = ref.watch(apiProvider);
    final info = await ref.watch(serverInfoProvider.future);
    if (api == null || server == null || info == null || !info.features.contains('ai')) {
      _server = null;
      return null;
    }
    final cache = ref.watch(localCacheProvider);
    _server = (api: api, serverId: server.id);
    ref.listen(eventStreamProvider, (_, next) {
      if (next case AsyncData(:final value)) {
        if (value.type == 'ai.status') {
          final SfmAiStatus status;
          try {
            status = aiStatusFromEvent(value.data);
          } on Object {
            return; // an event this app cannot read changes nothing
          }
          _events++;
          _lastEvent = status;
          state = AsyncData(status);
          unawaited(cache.putEntry(server.id, 'ai-status', jsonEncode(value.data)));
        } else if (value.type == SfmServerEvent.reconnected) {
          unawaited(refresh());
        }
      }
    });
    final events = _events;
    final status = await _fetch(api, server.id);
    return _events == events ? status : _lastEvent;
  }

  /// Asks the server again (after a reconnection, or when a screen wants it). A failure keeps what
  /// is shown, and an ai.status that came while asking wins over the answer.
  Future<void> refresh() async {
    final server = _server;
    if (server == null) {
      return;
    }
    final events = _events;
    try {
      final status = await _fetch(server.api, server.serverId);
      if (ref.mounted && _events == events) {
        state = AsyncData(status);
      }
    } on SfmApiException {
      // Offline or refused: what is shown stays until the next event or reconnection.
    }
  }

  Future<SfmAiStatus> _fetch(SfmApi api, String serverId) async => (await freshOrCached(
    cache: ref.read(localCacheProvider),
    serverId: serverId,
    key: 'ai-status',
    fetch: api.ai.status,
    fromApi: aiStatusFromApi,
    fromJson: (json) => aiStatusFromApi(ApiAiStatus.fromJson(json)),
  )).value;
}
