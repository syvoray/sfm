// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// The Riverpod providers of the apps (contract §6.2). runSfm overrides the platform services and
/// the local cache; tests also put the fake server's adapter, token stores and clock here.
library;

import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:dio/dio.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:path_provider/path_provider.dart';
import 'package:sfm_api/sfm_api.dart';

import 'platform.dart';
import 'src/ai/ai_admin_repository.dart';
import 'src/ai/ai_status.dart';
import 'src/ai/analysis_repository.dart';
import 'src/ai/ask_controller.dart';
import 'src/ai/pipeline_status.dart';
import 'src/ai/search_repository.dart';
import 'src/ai_models.dart';
import 'src/cache/local_cache.dart';
import 'src/connection/servers.dart';
import 'src/mapping.dart';
import 'src/media/voice_player.dart';
import 'src/media/voice_recorder.dart';
import 'src/models.dart';
import 'src/notes/file_notes.dart';
import 'src/notes/notes_repository.dart';
import 'src/repositories/files_repository.dart';
import 'src/repositories/nodes_repository.dart';
import 'src/repositories/tags_repository.dart';
import 'src/session/secure_token_store.dart';
import 'src/session/session_controller.dart';
import 'src/settings/settings_controller.dart';
import 'src/transfers/transfer_manager.dart';

final platformServicesProvider = Provider<PlatformServices>(
  (ref) => throw StateError('runSfm overrides platformServicesProvider'),
);

final localCacheProvider = Provider<LocalCache>(
  (ref) => throw StateError('runSfm overrides localCacheProvider'),
);

final appVersionProvider = Provider<String>((ref) => '0.1.0');

final clockProvider = Provider<DateTime Function()>((ref) => DateTime.now);

/// Null for the network; tests put the fake server here.
final apiAdapterProvider = Provider<HttpClientAdapter?>((ref) => null);

final tokenStoreFactoryProvider = Provider<TokenStore Function(String serverId)>(
  (ref) => SecureTokenStore.new,
);

final serverConnectionProvider =
    AsyncNotifierProvider<ServerConnectionController, ServerConnectionState>(
      ServerConnectionController.new,
    );

/// The API of the current server; null without one. Made again when the current server changes,
/// and closed when it is replaced.
final apiProvider = Provider<SfmApi?>((ref) {
  final current = ref.watch(
    serverConnectionProvider.select((s) {
      final server = s.value?.current;
      return server == null ? null : (server.id, server.baseUrl);
    }),
  );
  if (current == null) {
    return null;
  }
  final (id, baseUrl) = current;
  final api = SfmApi(
    baseUrl: baseUrl,
    tokens: ref.watch(tokenStoreFactoryProvider)(id),
    adapter: ref.watch(apiAdapterProvider),
    now: ref.watch(clockProvider),
  );
  ref.onDispose(api.close);
  return api;
});

final sessionControllerProvider = AsyncNotifierProvider<SessionController, SessionState>(
  SessionController.new,
);

/// How long an offline session waits before it asks the server again, try after try; the last
/// wait repeats until the server answers.
final offlineRecheckDelaysProvider = Provider<List<Duration>>(
  (ref) => const [
    Duration(seconds: 5),
    Duration(seconds: 15),
    Duration(seconds: 30),
    Duration(minutes: 1),
  ],
);

/// What the current server announces, kept under "server-info"; the cached copy when it cannot
/// be reached. Null without a server.
final serverInfoProvider = FutureProvider<SfmServerInfo?>((ref) async {
  // The connection before the api, which depends on it: read unlistened (paused), a change of
  // the api during the build would never be built again.
  final server = (await ref.watch(serverConnectionProvider.future)).current;
  final api = ref.watch(apiProvider);
  if (api == null || server == null) {
    return null;
  }
  final cache = ref.watch(localCacheProvider);
  try {
    final info = serverInfoFromApi(await api.serverInfo());
    await cache.putEntry(server.id, 'server-info', jsonEncode(serverInfoToJson(info)));
    return info;
  } on SfmApiException catch (e) {
    final cached = await cache.entry(server.id, 'server-info');
    if (!e.isTransient || cached == null) {
      rethrow;
    }
    return serverInfoFromJson(jsonDecode(cached.json) as Map<String, Object?>);
  }
});

/// The server's events, only while signed in and online; the stream stops on dispose.
final eventStreamProvider = StreamProvider<SfmServerEvent>((ref) {
  final session = ref.watch(sessionControllerProvider).value;
  final api = ref.watch(apiProvider);
  if (session is! SignedIn || session.offline || api == null) {
    return const Stream.empty();
  }
  final stream = api.events()..start();
  ref.onDispose(stream.stop);
  return stream.events;
});

final settingsControllerProvider = AsyncNotifierProvider<SettingsController, SfmSettings>(
  SettingsController.new,
);

/// The API and id of the current server; StateError without one (screens read the repositories
/// only when signed in).
(SfmApi, String) _currentServer(Ref ref) {
  final api = ref.watch(apiProvider);
  final serverId = ref.watch(serverConnectionProvider.select((s) => s.value?.current?.id));
  if (api == null || serverId == null) {
    throw StateError('no current server');
  }
  return (api, serverId);
}

final nodesRepositoryProvider = Provider<NodesRepository>((ref) {
  final (api, serverId) = _currentServer(ref);
  return NodesRepository(api: api, cache: ref.watch(localCacheProvider), serverId: serverId);
});

final filesRepositoryProvider = Provider<FilesRepository>((ref) {
  final (api, serverId) = _currentServer(ref);
  return FilesRepository(api: api, cache: ref.watch(localCacheProvider), serverId: serverId);
});

final tagsRepositoryProvider = Provider<TagsRepository>((ref) {
  final (api, serverId) = _currentServer(ref);
  return TagsRepository(api: api, serverId: serverId, baseUrl: api.baseUrl);
});

/// The transfers of the current server, started when made and disposed with it.
final transferManagerProvider = Provider<TransferManager>((ref) {
  final (api, serverId) = _currentServer(ref);
  final manager = TransferManager(
    api: api,
    cache: ref.watch(localCacheProvider),
    serverId: serverId,
    platform: ref.watch(platformServicesProvider),
    now: ref.watch(clockProvider),
  );
  unawaited(manager.start());
  ref.onDispose(manager.dispose);
  return manager;
});

// The AI features (contract §6.2).

final aiStatusProvider = AsyncNotifierProvider<AiStatusController, SfmAiStatus?>(
  AiStatusController.new,
);

final pipelineStatusProvider = NotifierProvider<PipelineStatusStore, Map<String, SfmPipeline>>(
  PipelineStatusStore.new,
);

final analysisRepositoryProvider = Provider<AnalysisRepository>((ref) {
  final (api, serverId) = _currentServer(ref);
  return AnalysisRepository(api: api, cache: ref.watch(localCacheProvider), serverId: serverId);
});

final aiAdminRepositoryProvider = Provider<AiAdminRepository>((ref) {
  final (api, _) = _currentServer(ref);
  return AiAdminRepository(api: api);
});

/// The taxonomy for category labels; const [] while the server lacks "ingestion" or before a
/// server is chosen.
final taxonomyProvider = FutureProvider<List<SfmTaxonomyCategory>>((ref) async {
  final info = await ref.watch(serverInfoProvider.future);
  if (info == null || !info.features.contains('ingestion')) {
    return const [];
  }
  return ref.watch(analysisRepositoryProvider).taxonomy();
});

final searchRepositoryProvider = Provider<SearchRepository>((ref) {
  final (api, _) = _currentServer(ref);
  return SearchRepository(api: api);
});

/// Auto-dispose: leaving the Ask screen cancels the question (P07 Review Focus 1 on the client
/// side).
final askControllerProvider = NotifierProvider.autoDispose<AskController, AskState>(
  AskController.new,
);

// Notes, recording and playback (beyond the contract, like P08's test seams: the factories and
// the directory are overridden in tests).

final notesRepositoryProvider = Provider<NotesRepository>((ref) {
  final (api, serverId) = _currentServer(ref);
  return NotesRepository(api: api, cache: ref.watch(localCacheProvider), serverId: serverId);
});

/// The notes of one file while a screen shows them: a tab left behind stops listening to the
/// event stream (each reconnection would read them all again) and lets its signed audio URLs go.
final fileNotesProvider = AsyncNotifierProvider.autoDispose
    .family<FileNotesController, List<SfmNote>, String>(FileNotesController.new);

final voiceRecorderFactoryProvider = Provider<VoiceRecorder Function()>(
  (ref) => RecordVoiceRecorder.new,
);

final voicePlayerFactoryProvider = Provider<VoicePlayer Function()>(
  (ref) => AudioplayersVoicePlayer.new,
);

/// Where recordings are made before they go up.
final recordingsDirectoryProvider = FutureProvider<Directory>((ref) => getTemporaryDirectory());
