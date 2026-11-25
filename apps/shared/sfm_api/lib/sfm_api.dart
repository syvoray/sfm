// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// Typed client of the SFM API (from the OpenAPI contract), tus client and SSE client.
library;

export 'models.dart';
export 'src/api.dart' show SfmApi;
export 'src/endpoints/admin_endpoints.dart' show AdminEndpoints;
export 'src/endpoints/ai_endpoints.dart' show AiEndpoints;
export 'src/endpoints/ask_endpoints.dart'
    show AskDelta, AskDone, AskEndpoints, AskError, AskEvent, AskSources;
export 'src/endpoints/auth_endpoints.dart' show AuthEndpoints;
export 'src/endpoints/files_endpoints.dart' show FilesEndpoints;
export 'src/endpoints/nodes_endpoints.dart' show NodesEndpoints;
export 'src/endpoints/notes_endpoints.dart' show NotesEndpoints;
export 'src/endpoints/search_endpoints.dart' show SearchEndpoints;
export 'src/endpoints/tags_endpoints.dart' show TagsEndpoints;
export 'src/errors.dart' show SfmApiException, SfmErrorKind;
export 'src/event_stream.dart' show EventStream, SfmServerEvent, SseParser;
export 'src/sse_decoder.dart' show SseDecoder, SseMessage;
export 'src/token_refresh.dart' show SessionEndReason;
export 'src/tokens.dart' show AuthTokens, MemoryTokenStore, TokenStore;
export 'src/tus_uploader.dart' show TusUpload, TusUploader;
