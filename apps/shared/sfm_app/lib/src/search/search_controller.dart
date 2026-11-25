// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';

/// A search and its pages so far.
@immutable
class SearchState {
  const SearchState({
    this.query = '',
    this.explicit = const SfmSearchFilters(),
    this.understand = true,
    this.result,
    this.hits = const [],
    this.loading = false,
    this.loadingMore = false,
    this.error,
  });

  final String query;
  final SfmSearchFilters explicit;
  final bool understand;

  /// The latest page (filters, degraded, cursor).
  final SfmSearchResult? result;

  /// Every page so far.
  final List<SfmSearchHit> hits;
  final bool loading;
  final bool loadingMore;
  final Object? error;

  @override
  bool operator ==(Object other) =>
      other is SearchState &&
      other.query == query &&
      other.explicit == explicit &&
      other.understand == understand &&
      other.result == result &&
      listEquals(other.hits, hits) &&
      other.loading == loading &&
      other.loadingMore == loadingMore &&
      other.error == error;

  @override
  int get hashCode => Object.hash(
    query,
    explicit,
    understand,
    result,
    Object.hashAll(hits),
    loading,
    loadingMore,
    error,
  );
}

class SearchController extends Notifier<SearchState> {
  /// A newer search makes the answers of older ones count for nothing.
  int _generation = 0;

  @override
  SearchState build() => const SearchState();

  /// A new search: explicit filters cleared, understand back to true. A blank query clears.
  Future<void> submit(String query) =>
      _search(SearchState(query: query.trim(), loading: query.trim().isNotEmpty));

  /// Removes a chip: the remaining applied filters become explicit; an inferred one also turns
  /// understanding off, so that it is not inferred again.
  Future<void> remove(SfmFilterValue value) {
    final result = state.result;
    if (result == null) {
      return Future.value();
    }
    return _search(
      SearchState(
        query: state.query,
        explicit: result.applied.without(value),
        understand: !result.inferred.values.contains(value) && state.understand,
        loading: true,
      ),
    );
  }

  Future<void> _search(SearchState next) async {
    final generation = ++_generation;
    state = next;
    if (next.query.isEmpty) {
      return;
    }
    try {
      final result = await ref
          .read(searchRepositoryProvider)
          .search(next.query, filters: next.explicit, understand: next.understand);
      if (generation == _generation) {
        state = SearchState(
          query: next.query,
          explicit: next.explicit,
          understand: next.understand,
          result: result,
          hits: result.hits,
        );
      }
    } on Exception catch (e) {
      if (generation == _generation) {
        state = SearchState(
          query: next.query,
          explicit: next.explicit,
          understand: next.understand,
          error: e,
        );
      }
    }
  }

  /// The next page, added to the hits; nothing without a cursor or while one is coming.
  Future<void> loadMore() async {
    final current = state;
    final cursor = current.result?.nextCursor;
    if (cursor == null || current.loadingMore || current.loading) {
      return;
    }
    final generation = _generation;
    state = _with(current, loadingMore: true);
    try {
      final page = await ref.read(searchRepositoryProvider).next(cursor);
      if (generation == _generation) {
        state = SearchState(
          query: current.query,
          explicit: current.explicit,
          understand: current.understand,
          result: page,
          hits: [...current.hits, ...page.hits],
        );
      }
    } on Exception catch (e) {
      if (generation == _generation) {
        state = _with(current, error: e);
      }
    }
  }

  static SearchState _with(SearchState s, {bool loadingMore = false, Object? error}) => SearchState(
    query: s.query,
    explicit: s.explicit,
    understand: s.understand,
    result: s.result,
    hits: s.hits,
    loadingMore: loadingMore,
    error: error,
  );
}

final searchControllerProvider = NotifierProvider.autoDispose<SearchController, SearchState>(
  SearchController.new,
);
