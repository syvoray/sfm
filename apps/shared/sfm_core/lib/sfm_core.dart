// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// Domain models, API mappers, repositories, session, local cache and transfers of the SFM apps.
/// What each platform provides is in package:sfm_core/platform.dart; the Riverpod providers are
/// in package:sfm_core/providers.dart.
library;

export 'src/ai/ai_admin_repository.dart';
export 'src/ai/ai_status.dart';
export 'src/ai/analysis_repository.dart';
export 'src/ai/ask_controller.dart';
export 'src/ai/pipeline_status.dart';
export 'src/ai/search_repository.dart';
export 'src/ai_mapping.dart';
export 'src/ai_models.dart';
export 'src/cache/database.dart' show SfmDatabase; // for runSfm and the tests
export 'src/cache/drift_local_cache.dart';
export 'src/cache/local_cache.dart';
export 'src/connection/local_address.dart';
export 'src/connection/server_address.dart';
export 'src/connection/servers.dart';
export 'src/ids.dart' show newUuid; // names of files made on the device
export 'src/mapping.dart';
export 'src/media/voice_player.dart';
export 'src/media/voice_recorder.dart';
export 'src/models.dart';
export 'src/notes/file_notes.dart';
export 'src/notes/notes_repository.dart';
export 'src/repositories/files_repository.dart';
export 'src/repositories/fresh.dart' show Fresh;
export 'src/repositories/nodes_repository.dart';
export 'src/repositories/tags_repository.dart';
export 'src/session/secure_token_store.dart';
export 'src/session/session_controller.dart';
export 'src/settings/settings_controller.dart';
export 'src/transfers/folder_plan.dart';
export 'src/transfers/transfer.dart';
export 'src/transfers/transfer_manager.dart';
