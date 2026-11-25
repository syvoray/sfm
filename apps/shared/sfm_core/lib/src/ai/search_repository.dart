// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:sfm_api/sfm_api.dart';

import '../ai_mapping.dart';
import '../ai_models.dart';
import '../mapping.dart';
import '../models.dart';

/// Search, its next pages, suggestions by name and similar files.
class SearchRepository {
  SearchRepository({required this._api});

  final SfmApi _api;
  ApiSearchRequest? _last; // the latest search, which next() continues

  Future<SfmSearchResult> search(
    String query, {
    SfmSearchFilters filters = const SfmSearchFilters(),
    bool understand = true,
    int limit = 20,
  }) async {
    final request = _last = ApiSearchRequest(
      query: query,
      filters: filters.isEmpty ? null : filtersToApi(filters),
      understand: understand ? null : false,
      limit: limit,
    );
    return searchResultFromApi(await _api.search.search(request), _api.baseUrl);
  }

  /// The next page of the same search: query is required by the schema, and the server reads the
  /// rest from the cursor (the same filters go along all the same).
  Future<SfmSearchResult> next(String cursor) async {
    final last = _last;
    if (last == null) {
      throw StateError('next() comes after search()');
    }
    final request = ApiSearchRequest(
      query: last.query,
      filters: last.filters,
      understand: last.understand,
      limit: last.limit,
      cursor: cursor,
    );
    return searchResultFromApi(await _api.search.search(request), _api.baseUrl);
  }

  Future<List<SfmFile>> suggest(String text, {int limit = 8}) async => [
    for (final f in await _api.search.suggest(text, limit: limit)) fileFromApi(f, _api.baseUrl),
  ];

  Future<List<SfmSearchHit>> similar(String fileId, {int limit = 10}) async =>
      searchResultFromApi(await _api.search.similar(fileId, limit: limit), _api.baseUrl).hits;
}
