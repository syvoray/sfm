// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:sfm_api/sfm_api.dart';

import '../mapping.dart';
import '../models.dart';

/// The tag catalogue of the personal space and the tags of files.
class TagsRepository {
  TagsRepository({required this._api, required this.serverId, required this._baseUrl});

  final SfmApi _api;
  final String serverId;
  final Uri _baseUrl;

  /// Every tag, A to Z, with the number of live files; prefix keeps those that start with it.
  Future<List<SfmTagCount>> list({String? prefix}) async => [
    for (final t in await _api.tags.list(prefix: prefix)) tagCountFromApi(t),
  ];

  /// The existing tag, with its first spelling, when the name is taken.
  Future<SfmTagCount> create(String name) async => tagCountFromApi(await _api.tags.create(name));

  /// Replaces the tags of a file. Send back an AI tag with source ai to keep it the AI's; one
  /// left out is rejected (never applied again).
  Future<SfmFile> setFileTags(String fileId, List<SfmTag> tags) async => fileFromApi(
    await _api.tags.setFileTags(fileId, [for (final t in tags) tagToApi(t)]),
    _baseUrl,
  );
}
