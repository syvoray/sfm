// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:sfm_api/sfm_api.dart';

import '../cache/local_cache.dart';
import '../mapping.dart';
import '../models.dart';
import 'fresh.dart';

/// Spaces, folders and the trash of one server. First pages and node metadata are kept in the
/// cache and come back from it, offline, when the server cannot be reached.
class NodesRepository {
  NodesRepository({required this._api, required this._cache, required this._serverId});

  final SfmApi _api;
  final LocalCache _cache;
  final String _serverId;

  /// Cache key "spaces".
  Future<List<SfmSpace>> spaces() async => (await freshOrCached(
    cache: _cache,
    serverId: _serverId,
    key: 'spaces',
    fetch: _api.nodes.spaces,
    fromApi: spacesFromApi,
    fromJson: spacesFromJson,
  )).value;

  /// The root of the personal space (the first space when none says personal).
  Future<String> personalRootId() async {
    final all = await spaces();
    return (all.where((s) => s.kind == 'personal').firstOrNull ?? all.first).rootId;
  }

  /// Each file of the page carries its SfmFile. Cache key `children:<id>:<sort>`, first page only.
  Future<Fresh<SfmPage<SfmNode>>> children(
    String folderId, {
    SfmNodeSort sort = SfmNodeSort.name,
    String? cursor,
  }) => freshOrCached(
    cache: _cache,
    serverId: _serverId,
    key: cursor == null ? 'children:$folderId:${sort.name}' : null,
    fetch: () => _api.nodes.children(folderId, sort: nodeSortToApi(sort), cursor: cursor),
    fromApi: (page) => nodePageFromApi(page, baseUrl: _api.baseUrl),
    fromJson: (json) => nodePageFromJson(json, baseUrl: _api.baseUrl),
  );

  /// With its ancestors. Cache key `node:<id>`.
  Future<Fresh<SfmNode>> node(String id) => freshOrCached(
    cache: _cache,
    serverId: _serverId,
    key: 'node:$id',
    fetch: () => _api.nodes.node(id),
    fromApi: nodeFromApi,
    fromJson: nodeFromJson,
  );

  Future<SfmNode> createFolder(String parentId, String name) async =>
      nodeFromApi(await _api.nodes.createFolder(parentId, name));

  Future<SfmNode> rename(String id, String name) async =>
      nodeFromApi(await _api.nodes.rename(id, name));

  Future<SfmNode> move(String id, String parentId) async =>
      nodeFromApi(await _api.nodes.move(id, parentId));

  /// Into parentId; a taken name becomes "name (2)".
  Future<SfmNode> copy(String id, String parentId) async =>
      nodeFromApi(await _api.nodes.copy(id, parentId));

  Future<void> trash(String id) => _api.nodes.trash(id);

  Future<SfmNode> restore(String id) async => nodeFromApi(await _api.nodes.restore(id));

  Future<SfmPage<SfmNode>> trashed({String? cursor}) async =>
      nodePageFromApi(await _api.nodes.trashed(cursor: cursor));

  Future<void> purge(String id) => _api.nodes.purge(id);
}
