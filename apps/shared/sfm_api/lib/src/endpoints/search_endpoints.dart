// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import '../api.dart';
import '../generated/generated.dart';

/// Search, suggestions by name, similar files, and the index (admins).
class SearchEndpoints {
  SearchEndpoints(this._api);

  final SfmApi _api;

  SearchApi get _search => SearchApi(_api.authed);
  IndexApi get _index => IndexApi(_api.authed);

  Future<ApiSearchResponse> search(ApiSearchRequest request) =>
      _api.call(() => _search.searchFiles(apiSearchRequest: request));

  Future<List<ApiFile>> suggest(String text, {int limit = 8}) async =>
      (await _api.call(() => _search.suggestFiles(q: text, limit: limit))).items;

  Future<ApiSearchResponse> similar(String fileId, {int limit = 10}) =>
      _api.call(() => _search.listSimilarFiles(id: fileId, limit: limit));

  Future<ApiIndexStatus> indexStatus() => _api.call(() => _index.getIndexStatus());

  /// Without quantization the body goes empty: the server keeps the current one.
  Future<ApiIndexStatus> reindex({ApiReindexRequestQuantizationEnum? quantization}) => _api.call(
    () => _index.startReindex(
      apiReindexRequest: quantization == null
          ? null
          : ApiReindexRequest(quantization: quantization),
    ),
  );
}
