// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import '../api.dart';
import '../generated/generated.dart';

/// Spaces and the tree of folders and files: listing, creating, renaming, moving, copying and the
/// trash.
class NodesEndpoints {
  NodesEndpoints(this._api);

  final SfmApi _api;

  NodesApi get _nodes => NodesApi(_api.authed);

  /// The spaces of the signed-in user, the personal space first (the route returns one page).
  Future<List<ApiSpace>> spaces() async => (await _api.call(_nodes.listSpaces)).items;

  /// A folder or file with its ancestors, from the space root to the parent.
  Future<ApiNode> node(String id) => _api.call(() => _nodes.getNode(id: id));

  /// One page of a folder's live children, folders first; each file carries its ApiFile.
  Future<ApiNodePage> children(
    String folderId, {
    ApiNodeSort sort = ApiNodeSort.name,
    String? cursor,
    int limit = 100,
  }) => _api.call(
    () => _nodes.listNodeChildren(id: folderId, sort: sort, cursor: cursor, limit: limit),
  );

  Future<ApiNode> createFolder(String parentId, String name) => _api.call(
    () => _nodes.createFolder(
      apiCreateFolderRequest: ApiCreateFolderRequest(parentId: parentId, name: name),
    ),
  );

  /// Renames a node; name_conflict when a live sibling has the name in any case.
  Future<ApiNode> rename(String id, String name) => _update(id, ApiUpdateNodeRequest(name: name));

  /// Moves a node into another folder of its space.
  Future<ApiNode> move(String id, String parentId) =>
      _update(id, ApiUpdateNodeRequest(parentId: parentId));

  /// Copies a file, or a folder with its live content, into parentId; a taken name becomes
  /// "name (2)".
  Future<ApiNode> copy(String id, String parentId, {String? name}) => _api.call(
    () => _nodes.copyNode(
      id: id,
      apiCopyNodeRequest: ApiCopyNodeRequest(
        parentId: parentId,
        name: name,
        onConflict: ApiCopyNodeRequestOnConflictEnum.rename,
      ),
    ),
  );

  /// Moves a node, and everything inside it, to the trash.
  Future<void> trash(String id) => _api.call(() => _nodes.trashNode(id: id));

  /// Takes a node out of the trash: as "name (2)" when its name was taken, in the space root when
  /// its folder is still in the trash.
  Future<ApiNode> restore(String id) => _api.call(() => _nodes.restoreNode(id: id));

  /// One page of what the user put in the trash, most recent first.
  Future<ApiNodePage> trashed({String? cursor, int limit = 50}) =>
      _api.call(() => _nodes.listTrash(cursor: cursor, limit: limit));

  /// Deletes a trashed node and everything inside it for good.
  Future<void> purge(String id) => _api.call(() => _nodes.purgeTrashedNode(id: id));

  Future<ApiNode> _update(String id, ApiUpdateNodeRequest request) =>
      _api.call(() => _nodes.updateNode(id: id, apiUpdateNodeRequest: request));
}
