// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import '../api.dart';
import '../generated/generated.dart';

/// The tag catalogue of a space and the tags of a file.
class TagsEndpoints {
  TagsEndpoints(this._api);

  final SfmApi _api;

  TagsApi get _tags => TagsApi(_api.authed);

  /// Every tag of a space (the personal one by default), A to Z, with the number of live files
  /// that carry it; prefix keeps the tags that start with it, in any case. Follows every page.
  Future<List<ApiTagCount>> list({String? spaceId, String? prefix}) async {
    final all = <ApiTagCount>[];
    String? cursor;
    do {
      final after = cursor;
      final page = await _api.call(
        () => _tags.listTags(spaceId: spaceId, q: prefix, limit: 200, cursor: after),
      );
      all.addAll(page.items);
      cursor = page.nextCursor;
    } while (cursor != null);
    return all;
  }

  /// Adds a tag to the catalogue of a space (the personal one by default); the existing tag, with
  /// its first spelling, when the name is taken.
  Future<ApiTagCount> create(String name, {String? spaceId}) => _api.call(
    () => _tags.createTag(
      apiCreateTagRequest: ApiCreateTagRequest(spaceId: spaceId, name: name),
    ),
  );

  /// Replaces the tags of a file. A tag sent back with source ai stays the AI's when the AI
  /// applied it; any other becomes the user's. An AI tag left out is rejected: the analysis will
  /// not apply it again.
  Future<ApiFile> setFileTags(String fileId, List<ApiTagInput> tags) => _api.call(
    () => _tags.setFileTags(
      id: fileId,
      apiSetFileTagsRequest: ApiSetFileTagsRequest(tags: tags),
    ),
  );
}
