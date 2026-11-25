// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:convert';
import 'dart:math';
import 'dart:typed_data';

import 'package:crypto/crypto.dart' as crypto;

import '../generated/generated.dart';
import 'fake_accounts.dart';
import 'fake_router.dart';
import 'fake_server.dart';

/// The 1×1 PNG (70 bytes, one pixel of the brand blue) the fake serves as every thumbnail.
/// Built and checked with Python's zlib and `file`; sfm_ui's tests keep a copy.
const List<int> onePixelPng = [
  0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x48, 0x44, 0x52, //
  0x00, 0x00, 0x00, 0x01, 0x00, 0x00, 0x00, 0x01, 0x08, 0x06, 0x00, 0x00, 0x00, 0x1F, 0x15, 0xC4,
  0x89, 0x00, 0x00, 0x00, 0x0D, 0x49, 0x44, 0x41, 0x54, 0x78, 0xDA, 0x63, 0x30, 0x0D, 0xB8, 0xF3,
  0x1F, 0x00, 0x04, 0x80, 0x02, 0x61, 0x80, 0xD0, 0x4B, 0x4B, 0x00, 0x00, 0x00, 0x00, 0x49, 0x45,
  0x4E, 0x44, 0xAE, 0x42, 0x60, 0x82,
];

/// A folder or a file of the fake server.
class FakeNode {
  FakeNode._({
    required this.id,
    required this.spaceId,
    required this.kind,
    required this._name,
    required this._parentId,
    required this.createdBy,
    required this.createdAt,
  }) : _updatedAt = createdAt;

  final String id;
  final String spaceId;
  final String kind; // folder | file
  final String createdBy;
  final DateTime createdAt;
  String _name;
  String? _parentId;
  DateTime _updatedAt;
  DateTime? _trashedAt;
  String? _trashRootId; // the node that went to the trash with this one inside; itself for a root
  final List<_Version> _versions = []; // oldest first: the last one is current
  final Map<String, _NodeTag> _tags = {}; // by name key, rejected AI tags included

  String get name => _name;

  /// Null only for a space root.
  String? get parentId => _parentId;

  /// The modification time the device gave for the current version.
  DateTime? get clientMTime => _current?.clientMTime;

  bool get trashed => _trashedAt != null;

  bool get _folder => kind == 'folder';
  _Version? get _current => _versions.lastOrNull;
}

class _Version {
  _Version({
    required this.id,
    required this.no,
    required List<int> bytes,
    required this.mime,
    required this.mediaKind,
    required this.clientMTime,
    required this.device,
    required this.createdBy,
    required this.createdAt,
    this.category,
    this.pipeline,
  }) : bytes = Uint8List.fromList(bytes),
       sha256 = crypto.sha256.convert(bytes).toString();

  final String id;
  final int no;
  final Uint8List bytes;
  final String sha256;
  final String mime;
  final String? mediaKind;
  String? category; // a taxonomy key, set by the analysis
  final DateTime? clientMTime;
  final String device;
  final String createdBy;
  final DateTime createdAt;
  final ApiPipelineStatus? pipeline;
}

class _NodeTag {
  _NodeTag(this.source);
  final String source; // user | ai
  bool rejected = false; // an AI tag the user removed: hidden, never applied again
}

/// What the t token of a content_url opens: one version of one file, for one user, until expiresAt.
typedef _Grant = ({String fileId, String versionId, String accountId, DateTime expiresAt});

const _sorts = {'name', 'recent', 'size'};
const _mediaKinds = {'document', 'image', 'audio', 'video', 'archive', 'code', 'data', 'other'};
const _maxNameBytes = 255;
const _maxRenameAttempts = 10000;
const _maxTagsPerFile = 50;
const _maxTagChars = 64;

/// The folders and files of the fake server (P02 part A, Tasks 8 to 14; part B, Task 11): the
/// tree, versions, trash, tags, favorites, signed content and thumbnails. Every account sees its
/// personal space only.
class FakeFiles {
  FakeFiles(this._server) {
    _server.accounts.onCreated(_addRoot);
  }

  /// How long a content_url works (SFM_CONTENT_URL_TTL).
  static const contentUrlTtl = Duration(hours: 6);

  final SfmFakeServer _server;
  final Map<String, FakeNode> _nodes = {};
  final Map<String, Map<String, String>> _catalogue = {}; // space id → tag key → first spelling
  final Map<String, Set<String>> _favorites = {}; // account id → file ids
  final Map<String, _Grant> _grants = {}; // t token → what it opens
  int _tokens = 0;

  void register(FakeRouter router) {
    void route(
      String method,
      String pattern,
      FakeResponse Function(FakeRequest r, Map<String, String> p, FakeCaller c) handler,
    ) => router.add(method, pattern, (r, p) => _server.authorized(r, (c) => handler(r, p, c)));

    route('GET', '/v1/spaces', _spaces);
    route('POST', '/v1/folders', _createFolder);
    route('GET', '/v1/nodes/{id}', _getNode);
    route('PATCH', '/v1/nodes/{id}', _updateNode);
    route('DELETE', '/v1/nodes/{id}', _trash);
    route('GET', '/v1/nodes/{id}/children', _children);
    route('POST', '/v1/nodes/{id}/copy', _copy);
    route('POST', '/v1/nodes/{id}/restore', _restore);
    route('GET', '/v1/trash', _trashed);
    route('DELETE', '/v1/trash/{id}', _purge);
    route('GET', '/v1/files', _listFiles);
    route('GET', '/v1/files/{id}', _getFile);
    route('GET', '/v1/files/{id}/versions', _versions);
    route('POST', '/v1/files/{id}/versions/{version_id}/restore', _restoreVersion);
    route('PUT', '/v1/files/{id}/tags', _setTags);
    route('PUT', '/v1/files/{id}/favorite', (r, p, c) => _favorite(p, c, on: true));
    route('DELETE', '/v1/files/{id}/favorite', (r, p, c) => _favorite(p, c, on: false));
    route('GET', '/v1/tags', _listTags);
    route('POST', '/v1/tags', _createTag);
    // Raw routes: the bearer token or the t token of a content_url.
    router
      ..add('GET', '/v1/files/{id}/content', (r, p) => _content(r, p['id']!, head: false))
      ..add('HEAD', '/v1/files/{id}/content', (r, p) => _content(r, p['id']!, head: true))
      ..add('GET', '/v1/files/{id}/thumbnail', (r, p) => _thumbnail(r, p['id']!));
  }

  // Seeding and inspection, for SfmFakeServer.

  FakeNode seedFolder(FakeAccount owner, String parentId, String name) {
    final parent = _seedParent(owner, parentId);
    if (_liveChild(parent.id, _key(name)) != null) {
      throw StateError('"$name" is taken in folder $parentId');
    }
    return _add(owner, parent, 'folder', name);
  }

  FakeNode seedFile(
    FakeAccount owner,
    String parentId,
    String name,
    List<int> bytes, {
    String mime = 'text/plain',
    String? mediaKind,
    DateTime? clientMTime,
    Map<String, Object?>? pipeline,
  }) {
    final kind = mediaKind ?? mediaKindOf(mime);
    if (!_mediaKinds.contains(kind)) {
      throw ArgumentError.value(mediaKind, 'mediaKind', 'not a media kind of the contract');
    }
    final parent = _seedParent(owner, parentId);
    final (file, _, refused) = putFile(
      owner,
      parent.id,
      name,
      bytes,
      onConflict: 'version',
      mime: mime,
      mediaKind: kind,
      clientMTime: clientMTime,
      pipeline: pipeline == null ? null : ApiPipelineStatus.fromJson(pipeline),
    );
    if (refused != null) {
      throw StateError('"$name" is a folder in folder $parentId');
    }
    return file!;
  }

  /// A version from bytes in parentId, a live folder, as files.PutFileTx makes it: a new file; on
  /// a live sibling with the name, a new version of it (version, when it is a file), a new file
  /// under a free name (rename), or name_conflict (fail, or a folder has the name). Returns the
  /// file and the new version's id, or the problem. mime defaults from the name's extension.
  (FakeNode?, String?, FakeResponse?) putFile(
    FakeAccount by,
    String parentId,
    String name,
    List<int> bytes, {
    required String onConflict,
    String? mime,
    String? mediaKind,
    DateTime? clientMTime,
    String device = '',
    ApiPipelineStatus? pipeline,
  }) {
    final parent = _nodes[parentId]!;
    final sibling = _liveChild(parent.id, _key(name));
    FakeNode file;
    if (sibling == null) {
      file = _add(by, parent, 'file', name);
    } else if (onConflict == 'version' && !sibling._folder) {
      file = sibling;
    } else {
      final free = onConflict == 'rename' ? _freeName(parent.id, name) : null;
      if (free == null) {
        return (null, null, _nameConflict());
      }
      file = _add(by, parent, 'file', free);
    }
    final type = mime == null || mime.isEmpty ? mimeOf(name) : mime;
    final version = _addVersion(
      file,
      by.id,
      bytes,
      mime: type,
      mediaKind: mediaKind ?? mediaKindOf(type),
      clientMTime: clientMTime,
      device: device,
      pipeline: pipeline,
    );
    return (file, version.id, null);
  }

  /// Where an upload goes (P02A's upload target): parent_id, a live folder of the account's
  /// space; else the root of space_id, which must be the account's; else the account's root.
  (String?, FakeResponse?) uploadTarget(FakeAccount account, String? parentId, String? spaceId) {
    if (parentId != null && parentId.isNotEmpty) {
      final parent = _nodes[parentId];
      if (parent == null || parent.spaceId != account.spaceId || parent.trashed) {
        return (null, _nodeNotFound());
      }
      return parent._folder ? (parent.id, null) : (null, _notAFolder());
    }
    if (spaceId != null && spaceId.isNotEmpty && spaceId != account.spaceId) {
      return (null, _spaceNotFound());
    }
    return (account.rootId, null);
  }

  /// The folder a finished upload lands in: the recorded one while it is a live folder of the
  /// account's space, else the account's root, so that the bytes are never lost.
  String uploadDestination(FakeAccount account, String parentId) {
    final parent = _nodes[parentId];
    final live = parent != null && parent.spaceId == account.spaceId && !parent.trashed;
    return live && parent._folder ? parent.id : account.rootId;
  }

  FakeNode? nodeAt(FakeAccount owner, String path) {
    var node = _nodes[owner.rootId];
    for (final part in path.split('/').where((p) => p.isNotEmpty)) {
      node = node == null ? null : _liveChild(node.id, _key(part));
    }
    return node == null || node.trashed ? null : node;
  }

  List<int>? contentOf(String fileId) => _nodes[fileId]?._current?.bytes.asUnmodifiableView();

  int versionCountOf(String fileId) => _nodes[fileId]?._versions.length ?? 0;

  /// Applies names as the AI's tags, as the analysis does: a name the user applied or rejected
  /// stays as it is, and an AI tag left out goes away (no rejection).
  void setAiTags(String fileId, List<String> names) {
    final file = _nodes[fileId];
    if (file == null || file._folder) {
      throw StateError('no file $fileId');
    }
    final wanted = <String, String>{};
    for (final raw in names) {
      final name = _cleanTag(raw);
      if (name != null) {
        wanted.putIfAbsent(_key(name), () => name);
      }
    }
    final before = {for (final e in file._tags.entries) e.key: (e.value.source, e.value.rejected)};
    var visible = file._tags.entries
        .where((e) => e.value.source == 'user' || (!e.value.rejected && wanted.containsKey(e.key)))
        .length;
    for (final MapEntry(:key, value: name) in wanted.entries) {
      if (file._tags.containsKey(key)) {
        continue;
      }
      if (visible >= _maxTagsPerFile) {
        break;
      }
      visible++;
      _catalogueOf(file.spaceId).putIfAbsent(key, () => name);
      file._tags[key] = _NodeTag('ai');
    }
    file._tags.removeWhere((k, t) => !wanted.containsKey(k) && t.source == 'ai' && !t.rejected);
    final after = {for (final e in file._tags.entries) e.key: (e.value.source, e.value.rejected)};
    if (before.length != after.length || before.entries.any((e) => after[e.key] != e.value)) {
      _changed(file, 'tags_changed');
    }
  }

  /// The type of a name's extension, for a file sent without one; application/octet-stream when
  /// the extension says nothing.
  static String mimeOf(String name) {
    final dot = name.lastIndexOf('.');
    return switch (dot < 0 ? '' : name.substring(dot + 1).toLowerCase()) {
      'txt' => 'text/plain',
      'md' => 'text/markdown',
      'csv' => 'text/csv',
      'json' => 'application/json',
      'pdf' => 'application/pdf',
      'zip' => 'application/zip',
      'png' => 'image/png',
      'jpg' || 'jpeg' => 'image/jpeg',
      'heic' => 'image/heic',
      'mp3' => 'audio/mpeg',
      'm4a' => 'audio/mp4',
      'mp4' => 'video/mp4',
      'mov' => 'video/quicktime',
      _ => 'application/octet-stream',
    };
  }

  /// name as the server accepts it (files.CleanName), or null.
  static String? cleanName(String name) => _cleanName(name);

  /// The media kind P02B's probe gives a MIME type: image/*, audio/* and video/* are themselves;
  /// application/pdf and text/* are document; the rest is other.
  static String mediaKindOf(String mime) {
    final type = mime.split(';').first.trim().toLowerCase();
    return switch (type.split('/').first) {
      'image' => 'image',
      'audio' => 'audio',
      'video' => 'video',
      'text' => 'document',
      _ when type == 'application/pdf' => 'document',
      _ => 'other',
    };
  }

  // Spaces and the tree.

  FakeResponse _spaces(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final a = c.account;
    final personal = ApiSpace(
      id: a.spaceId,
      kind: ApiSpaceKindEnum.personal,
      name: 'Personal',
      role: ApiSpaceRoleEnum.owner,
      rootId: a.rootId,
      metadataLanguage: a.locale,
    );
    return FakeResponse.json(200, ApiSpacePage(items: [personal], nextCursor: null).toJson());
  }

  FakeResponse _createFolder(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final body = r.jsonObject();
    final parentId = body?['parent_id'];
    final raw = body?['name'];
    if (parentId is! String || raw is! String) {
      return FakeResponse.badRequest();
    }
    final name = _cleanName(raw);
    if (name == null) {
      return _invalidName();
    }
    final parent = _visible(c, parentId);
    if (parent == null) {
      return _nodeNotFound();
    }
    final refused = _notLiveFolder(parent) ?? _taken(parent.id, name);
    if (refused != null) {
      return refused;
    }
    return FakeResponse.json(201, _node(_add(c.account, parent, 'folder', name)).toJson());
  }

  FakeResponse _getNode(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final node = _visible(c, p['id']!);
    if (node == null) {
      return _nodeNotFound();
    }
    final chain = _chain(node)..removeLast();
    final ancestors = [for (final a in chain) ApiNodeRef(id: a.id, name: a._name)];
    return FakeResponse.json(200, _node(node, ancestors: ancestors).toJson());
  }

  FakeResponse _updateNode(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final body = r.jsonObject();
    final raw = body?['name'];
    final parentId = body?['parent_id'];
    if (body == null ||
        (raw != null && raw is! String) ||
        (parentId != null && parentId is! String)) {
      return FakeResponse.badRequest();
    }
    final node = _visible(c, p['id']!);
    if (node == null) {
      return _nodeNotFound();
    }
    final oldParent = node._parentId;
    if (oldParent == null) {
      return _cannotModifyRoot();
    }
    if (raw == null && parentId == null) {
      return FakeResponse.problem(
        422,
        'nothing_to_change',
        detail: 'give a new name, a new parent or both',
      );
    }
    final name = raw is String ? _cleanName(raw) : node._name;
    if (name == null) {
      return _invalidName();
    }
    final dest = parentId is String ? _visible(c, parentId) : _nodes[oldParent];
    if (dest == null || node.trashed) {
      return _nodeNotFound();
    }
    if (dest.id != oldParent) {
      final refused = _notLiveFolder(dest);
      if (refused != null) {
        return refused;
      }
      if (_chain(dest).contains(node)) {
        return FakeResponse.problem(
          422,
          'move_into_itself',
          detail: 'a folder cannot move into itself',
        );
      }
    }
    final sibling = _liveChild(dest.id, _key(name));
    if (sibling != null && sibling != node) {
      return _nameConflict(); // never with itself: a.txt → A.txt
    }
    final moved = dest.id != oldParent;
    node
      .._name = name
      .._parentId = dest.id
      .._updatedAt = _server.now;
    _changed(node, moved ? 'node_moved' : 'node_updated');
    return FakeResponse.json(200, _node(node).toJson());
  }

  FakeResponse _children(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final sort = r.uri.queryParameters['sort'] ?? 'name';
    if (!_sorts.contains(sort)) {
      return _invalidSort();
    }
    final folder = _visible(c, p['id']!);
    if (folder == null || folder.trashed) {
      return _nodeNotFound();
    }
    if (!folder._folder) {
      return _notAFolder();
    }
    final children = _nodes.values.where((n) => n._parentId == folder.id && !n.trashed).toList()
      ..sort(_order(sort));
    final (items, next) = page(r, children);
    final nodes = [for (final n in items) _node(n, file: n._folder ? null : _file(n, c.account))];
    return FakeResponse.json(200, ApiNodePage(items: nodes, nextCursor: next).toJson());
  }

  FakeResponse _copy(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final body = r.jsonObject();
    final parentId = body?['parent_id'];
    final raw = body?['name'];
    final policy = body?['on_conflict'] ?? 'rename';
    if (parentId is! String || (raw != null && raw is! String)) {
      return FakeResponse.badRequest();
    }
    if (policy != 'rename' && policy != 'fail') {
      return FakeResponse.problem(
        422,
        'invalid_on_conflict',
        detail: 'on_conflict must be rename or fail',
      );
    }
    final source = _visible(c, p['id']!);
    if (source == null || source.trashed) {
      return _nodeNotFound();
    }
    var name = _cleanName(raw is String && raw.isNotEmpty ? raw : source._name);
    if (name == null) {
      return _invalidName();
    }
    final dest = _visible(c, parentId);
    if (dest == null) {
      return _nodeNotFound();
    }
    final refused = _notLiveFolder(dest);
    if (refused != null) {
      return refused;
    }
    if (source._folder && _chain(dest).contains(source)) {
      return FakeResponse.problem(
        422,
        'copy_into_itself',
        detail: 'a folder cannot be copied into itself',
      );
    }
    if (_liveChild(dest.id, _key(name)) != null) {
      name = policy == 'fail' ? null : _freeName(dest.id, name);
      if (name == null) {
        return _nameConflict();
      }
    }
    return FakeResponse.json(201, _node(_copyTree(source, dest, name, c.account)).toJson());
  }

  FakeNode _copyTree(FakeNode source, FakeNode parent, String name, FakeAccount by) {
    final copy = _add(by, parent, source.kind, name);
    final v = source._current;
    if (v != null) {
      _addVersion(
        copy,
        by.id,
        v.bytes,
        mime: v.mime,
        mediaKind: v.mediaKind,
        clientMTime: v.clientMTime,
        category: v.category,
      );
    }
    final children = _nodes.values
        .where((n) => n._parentId == source.id && !n.trashed)
        .toList(); // before the copies join the map
    for (final child in children) {
      _copyTree(child, copy, child._name, by);
    }
    return copy;
  }

  // The trash.

  FakeResponse _trash(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final node = _visible(c, p['id']!);
    if (node == null) {
      return _nodeNotFound();
    }
    if (node._parentId == null) {
      return _cannotModifyRoot();
    }
    if (!node.trashed) {
      for (final n in _subtree(node).where((n) => !n.trashed)) {
        n
          .._trashedAt = _server.now
          .._trashRootId = node.id;
        _changed(n, 'node_trashed');
      }
    }
    return FakeResponse(204);
  }

  FakeResponse _trashed(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final roots =
        _nodes.values
            .where((n) => n.spaceId == c.account.spaceId && n._trashRootId == n.id)
            .toList()
          ..sort((a, b) {
            final byTime = b._trashedAt!.compareTo(a._trashedAt!);
            return byTime != 0 ? byTime : b.id.compareTo(a.id);
          });
    final (items, next) = page(r, roots);
    final nodes = [for (final n in items) _node(n)];
    return FakeResponse.json(200, ApiNodePage(items: nodes, nextCursor: next).toJson());
  }

  FakeResponse _restore(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final node = _visible(c, p['id']!);
    if (node == null) {
      return _nodeNotFound();
    }
    final refused = _notTrashRoot(node);
    if (refused != null) {
      return refused;
    }
    // The old folder when it is still live; the space root otherwise.
    final parent = _nodes[node._parentId];
    final dest = parent != null && !parent.trashed && parent._folder ? parent : _chain(node).first;
    var name = node._name;
    if (_liveChild(dest.id, _key(name)) != null) {
      final free = _freeName(dest.id, name);
      if (free == null) {
        return _nameConflict();
      }
      name = free;
    }
    if (dest != parent || name != node._name) {
      node
        .._parentId = dest.id
        .._name = name
        .._updatedAt = _server.now;
    }
    for (final n in _nodes.values.where((n) => n._trashRootId == node.id)) {
      n
        .._trashedAt = null
        .._trashRootId = null;
      _changed(n, 'node_restored');
    }
    return FakeResponse.json(200, _node(node).toJson());
  }

  FakeResponse _purge(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final node = _visible(c, p['id']!);
    if (node == null) {
      return _nodeNotFound();
    }
    final refused = _notTrashRoot(node);
    if (refused != null) {
      return refused;
    }
    for (final n in _subtree(node)) {
      _nodes.remove(n.id);
      _changed(n, 'node_purged');
      for (final favorites in _favorites.values) {
        favorites.remove(n.id);
      }
    }
    return FakeResponse(204);
  }

  // Files.

  FakeResponse _listFiles(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final q = r.uri.queryParameters;
    final sort = q['sort'] ?? 'recent';
    if (!_sorts.contains(sort)) {
      return _invalidSort();
    }
    final kind = q['media_kind'];
    if (kind != null && !_mediaKinds.contains(kind)) {
      return FakeResponse.problem(422, 'invalid_media_kind', detail: 'unknown media kind');
    }
    final space = q['space_id'];
    if (space != null && space != c.account.spaceId) {
      return _spaceNotFound();
    }
    final category = q['category'];
    final tag = q['tag'];
    final favorites = q['favorite'] == 'true' ? _favorites[c.account.id] ?? const {} : null;
    final files = _nodes.values.where((n) {
      final v = n._current;
      return n.spaceId == c.account.spaceId &&
          v != null &&
          !n.trashed &&
          (kind == null || v.mediaKind == kind) &&
          (category == null || v.category == category) &&
          (tag == null || n._tags[_key(tag)]?.rejected == false) &&
          (favorites == null || favorites.contains(n.id));
    }).toList()..sort(_order(sort));
    final (items, next) = page(r, files);
    final listed = ApiFilePage(
      items: [for (final n in items) _file(n, c.account)],
      nextCursor: next,
    );
    return FakeResponse.json(200, listed.toJson());
  }

  FakeResponse _getFile(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final node = _visible(c, p['id']!);
    if (node == null || node._folder || node.trashed) {
      return _fileNotFound();
    }
    return FakeResponse.json(200, _file(node, c.account).toJson());
  }

  FakeResponse _versions(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final node = _visible(c, p['id']!);
    if (node == null) {
      return _nodeNotFound();
    }
    if (node._folder) {
      return _fileNotFound();
    }
    final current = node._current;
    final versions = [
      for (final v in node._versions.reversed)
        ApiFileVersion(
          id: v.id,
          versionNo: v.no,
          size: v.bytes.length,
          mime: v.mime,
          sha256: v.sha256,
          clientMtime: v.clientMTime,
          device: v.device,
          createdBy: v.createdBy,
          createdAt: v.createdAt,
          current: v == current,
        ),
    ];
    return FakeResponse.json(200, ApiFileVersionPage(items: versions, nextCursor: null).toJson());
  }

  FakeResponse _restoreVersion(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final node = _visible(c, p['id']!);
    if (node == null) {
      return _nodeNotFound();
    }
    if (node._folder) {
      return _fileNotFound();
    }
    if (node.trashed) {
      return _nodeNotFound();
    }
    final old = node._versions.where((v) => v.id == p['version_id']).firstOrNull;
    if (old == null) {
      return _versionNotFound();
    }
    _addVersion(
      node,
      c.account.id,
      old.bytes,
      mime: old.mime,
      mediaKind: old.mediaKind,
      clientMTime: old.clientMTime,
      category: old.category,
    );
    return FakeResponse.json(200, _file(node, c.account).toJson());
  }

  FakeResponse _favorite(Map<String, String> p, FakeCaller c, {required bool on}) {
    final node = _visible(c, p['id']!);
    if (node == null || node.trashed) {
      return _nodeNotFound();
    }
    if (node._folder) {
      return _notAFile();
    }
    final mine = _favorites.putIfAbsent(c.account.id, () => {});
    if (on ? mine.add(node.id) : mine.remove(node.id)) {
      _changed(node, 'favorite_changed'); // only when the state changes
    }
    return FakeResponse(204);
  }

  // Tags.

  FakeResponse _setTags(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final list = r.jsonObject()?['tags'];
    if (list is! List) {
      return FakeResponse.badRequest();
    }
    final wanted = <String, ({String name, Object? source})>{};
    for (final item in list) {
      final raw = item is Map ? item['name'] : null;
      if (raw is! String) {
        return FakeResponse.badRequest();
      }
      final name = _cleanTag(raw);
      if (name == null) {
        return _invalidTag();
      }
      wanted.putIfAbsent(_key(name), () => (name: name, source: (item as Map)['source']));
    }
    if (wanted.length > _maxTagsPerFile) {
      return FakeResponse.problem(422, 'too_many_tags', detail: 'a file has at most 50 tags');
    }
    final file = _visible(c, p['id']!);
    if (file == null) {
      return _nodeNotFound();
    }
    if (file._folder) {
      return _notAFile();
    }
    if (file.trashed) {
      return _nodeNotFound();
    }
    for (final MapEntry(:key, value: (:name, :source)) in wanted.entries) {
      _catalogueOf(file.spaceId).putIfAbsent(key, () => name);
      // An AI tag sent back as ai stays the AI's; any other tag sent becomes the user's.
      final had = file._tags[key];
      final ai = had != null && had.source == 'ai' && !had.rejected && source == 'ai';
      file._tags[key] = _NodeTag(ai ? 'ai' : 'user');
    }
    for (final key in file._tags.keys.toList()) {
      final tag = file._tags[key]!;
      if (wanted.containsKey(key)) {
        continue;
      }
      if (tag.source == 'ai') {
        tag.rejected = true; // re-analysis will not apply it again
      } else {
        file._tags.remove(key);
      }
    }
    _changed(file, 'tags_changed');
    return FakeResponse.json(200, _file(file, c.account).toJson());
  }

  FakeResponse _listTags(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final space = r.uri.queryParameters['space_id'] ?? c.account.spaceId;
    if (space != c.account.spaceId) {
      return _spaceNotFound();
    }
    final prefix = _key(r.uri.queryParameters['q'] ?? '');
    final catalogue = _catalogueOf(space);
    final keys = catalogue.keys.where((k) => k.startsWith(prefix)).toList()..sort();
    final (items, next) = page(r, keys);
    final counts = [
      for (final k in items) ApiTagCount(name: catalogue[k]!, files: _filesTagged(space, k)),
    ];
    return FakeResponse.json(200, ApiTagCountPage(items: counts, nextCursor: next).toJson());
  }

  FakeResponse _createTag(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final body = r.jsonObject();
    final raw = body?['name'];
    final space = body?['space_id'] ?? c.account.spaceId;
    if (raw is! String || space is! String) {
      return FakeResponse.badRequest();
    }
    if (space != c.account.spaceId) {
      return _spaceNotFound();
    }
    final name = _cleanTag(raw);
    if (name == null) {
      return _invalidTag();
    }
    final catalogue = _catalogueOf(space);
    final key = _key(name);
    final created = !catalogue.containsKey(key);
    final kept = catalogue.putIfAbsent(key, () => name); // the first spelling stays
    final count = ApiTagCount(name: kept, files: _filesTagged(space, key));
    return FakeResponse.json(created ? 201 : 200, count.toJson());
  }

  int _filesTagged(String spaceId, String key) => _nodes.values
      .where((n) => n.spaceId == spaceId && !n.trashed && n._tags[key]?.rejected == false)
      .length;

  Map<String, String> _catalogueOf(String spaceId) => _catalogue.putIfAbsent(spaceId, () => {});

  // Content and thumbnails.

  FakeResponse _content(FakeRequest r, String id, {required bool head}) {
    final (viewer, tokenVersion, denied) = _contentCaller(r, id);
    if (denied != null) {
      return denied;
    }
    final file = _nodes[id];
    if (file == null || file.spaceId != viewer!.spaceId || file._folder || file.trashed) {
      return _fileNotFound();
    }
    var versionId = tokenVersion ?? file._current!.id;
    final asked = r.uri.queryParameters['version'] ?? '';
    if (asked.isNotEmpty) {
      if (tokenVersion != null && asked != tokenVersion) {
        return _versionNotFound(); // a t token opens the version it was issued for, only that one
      }
      versionId = asked;
    }
    final v = file._versions.where((v) => v.id == versionId).firstOrNull;
    if (v == null) {
      return _versionNotFound();
    }
    final disposition = r.uri.queryParameters['download'] == 'true' ? 'attachment' : 'inline';
    final filename = Uri.encodeComponent(file._name);
    return _serve(
      r,
      v.bytes,
      etag: '"${v.sha256}"',
      headers: {
        'content-type': v.mime.isEmpty ? 'application/octet-stream' : v.mime,
        'content-disposition': "$disposition; filename*=utf-8''$filename",
      },
      head: head,
    );
  }

  FakeResponse _thumbnail(FakeRequest r, String id) {
    final asked = r.uri.queryParameters['size'] ?? '';
    final size = asked.isEmpty ? 256 : int.tryParse(asked);
    if (size != 256 && size != 1024) {
      return FakeResponse.problem(422, 'invalid_size', detail: 'size must be 256 or 1024');
    }
    final (viewer, tokenVersion, denied) = _contentCaller(r, id);
    if (denied != null) {
      return denied;
    }
    final node = _nodes[id];
    if (node == null || node.spaceId != viewer!.spaceId) {
      return _nodeNotFound();
    }
    if (node._folder) {
      return _fileNotFound();
    }
    final v = tokenVersion == null
        ? node._current!
        : node._versions.where((v) => v.id == tokenVersion).firstOrNull;
    if (v == null) {
      return _versionNotFound();
    }
    if (v.mediaKind != 'image' && v.mediaKind != 'video') {
      return FakeResponse.problem(404, 'no_thumbnail', detail: 'this file has no thumbnail yet');
    }
    return _serve(
      r,
      Uint8List.fromList(onePixelPng),
      etag: '"${v.sha256}-$size"',
      headers: {'content-type': 'image/png'}, // the server's are JPEG; clients do not look
      head: false,
    );
  }

  /// The caller of a raw route: the account of a valid bearer token (any version), else that of a
  /// live t token issued for this file (its version only), else the 401 to answer.
  (FakeAccount?, String?, FakeResponse?) _contentCaller(FakeRequest r, String fileId) {
    if (r.header('authorization') != null) {
      final (caller, _) = _server.accounts.authenticate(r);
      if (caller != null) {
        return (caller.account, null, null);
      }
    }
    final grant = _grants[r.uri.queryParameters['t'] ?? ''];
    final account = grant == null ? null : _server.accounts.byId(grant.accountId);
    if (grant == null ||
        account == null ||
        grant.fileId != fileId ||
        !_server.now.isBefore(grant.expiresAt)) {
      final denied = FakeResponse.problem(
        401,
        'unauthenticated',
        detail: 'the link is invalid or has expired',
        headers: {'www-authenticate': 'Bearer'},
      );
      return (null, null, denied);
    }
    return (account, grant.versionId, null);
  }

  /// Bytes as Go's http.ServeContent serves them: If-None-Match (304), If-Range with the ETag, and
  /// one byte range (206, or 416 with Content-Range `bytes */<size>`); a list of ranges gets
  /// everything, as does an If-Range that is not the current ETag (dates included).
  FakeResponse _serve(
    FakeRequest r,
    Uint8List bytes, {
    required String etag,
    required Map<String, String> headers,
    required bool head,
  }) {
    final common = {
      ...headers,
      'etag': etag,
      'cache-control': 'private, no-cache',
      'accept-ranges': 'bytes',
      'x-content-type-options': 'nosniff',
    };
    if (_anyMatches(r.header('if-none-match'), etag)) {
      return FakeResponse(304, headers: {'etag': etag, 'cache-control': 'private, no-cache'});
    }
    final ifRange = r.header('if-range');
    final range = ifRange == null || ifRange == etag ? r.header('range') : null;
    final size = bytes.length;
    if (range != null && !range.contains(',')) {
      final (start, end) = _byteRange(range, size);
      if (start < 0) {
        return FakeResponse(416, headers: {if (start == -1) 'content-range': 'bytes */$size'});
      }
      return FakeResponse(
        206,
        headers: {
          ...common,
          'content-range': 'bytes $start-$end/$size',
          'content-length': '${end - start + 1}',
        },
        body: head ? null : Stream.value(bytes.sublist(start, end + 1)),
      );
    }
    return FakeResponse(
      200,
      headers: {...common, 'content-length': '$size'},
      body: head ? null : Stream.value(bytes),
    );
  }

  // The tree.

  void _addRoot(FakeAccount a) {
    final root = _nodes[a.rootId] = FakeNode._(
      id: a.rootId,
      spaceId: a.spaceId,
      kind: 'folder',
      name: '',
      parentId: null,
      createdBy: a.id,
      createdAt: a.createdAt,
    );
    _changed(root, 'node_created');
  }

  FakeNode _add(FakeAccount by, FakeNode parent, String kind, String name) {
    final node = FakeNode._(
      id: _server.newId(),
      spaceId: parent.spaceId,
      kind: kind,
      name: name,
      parentId: parent.id,
      createdBy: by.id,
      createdAt: _server.now,
    );
    _nodes[node.id] = node;
    _changed(node, 'node_created');
    return node;
  }

  /// Logs a change of the files service: node.changed on the space's event streams.
  void _changed(FakeNode node, String op) => _server.events.nodeChanged(node.spaceId, node.id, op);

  _Version _addVersion(
    FakeNode file,
    String by,
    List<int> bytes, {
    required String mime,
    required String? mediaKind,
    required DateTime? clientMTime,
    String? category,
    String device = '',
    ApiPipelineStatus? pipeline,
  }) {
    final version = _Version(
      id: _server.newId(),
      no: (file._current?.no ?? 0) + 1,
      bytes: bytes,
      mime: mime,
      mediaKind: mediaKind,
      clientMTime: clientMTime,
      device: device,
      createdBy: by,
      createdAt: _server.now,
      category: category,
      pipeline: pipeline,
    );
    file._versions.add(version);
    file._updatedAt = _server.now;
    if (file._versions.length > 1) {
      _changed(file, 'node_updated'); // version 1 came with node_created
    }
    return version;
  }

  FakeNode _seedParent(FakeAccount owner, String parentId) {
    final parent = _nodes[parentId];
    if (parent == null || parent.spaceId != owner.spaceId || parent.trashed || !parent._folder) {
      throw StateError('$parentId is not a live folder of ${owner.email}');
    }
    return parent;
  }

  /// The node when it is in the caller's space; null for anything the caller cannot see.
  FakeNode? _visible(FakeCaller c, String id) {
    final node = _nodes[id];
    return node != null && node.spaceId == c.account.spaceId ? node : null;
  }

  FakeNode? _liveChild(String parentId, String key) => _nodes.values
      .where((n) => n._parentId == parentId && !n.trashed && _key(n._name) == key)
      .firstOrNull;

  /// The nodes from the space root down to node itself.
  List<FakeNode> _chain(FakeNode node) {
    final chain = [node];
    for (var up = _nodes[node._parentId]; up != null; up = _nodes[up._parentId]) {
      chain.insert(0, up);
    }
    return chain;
  }

  /// node and everything below it, trashed or not.
  List<FakeNode> _subtree(FakeNode node) {
    final all = [node];
    for (var i = 0; i < all.length; i++) {
      all.addAll(_nodes.values.where((n) => n._parentId == all[i].id));
    }
    return all;
  }

  /// name with " (n)" before its extension, for the first n from 2 that is free in parentId.
  String? _freeName(String parentId, String name) {
    for (var n = 2; n < _maxRenameAttempts; n++) {
      final candidate = _numbered(name, n);
      if (_liveChild(parentId, _key(candidate)) == null) {
        return candidate;
      }
    }
    return null;
  }

  /// Folders first, then by name (A to Z), recent (newest change first) or size (largest first);
  /// ties by id, as the server's keyset order.
  static int Function(FakeNode, FakeNode) _order(String sort) => (a, b) {
    final byKind = (a._folder ? 0 : 1) - (b._folder ? 0 : 1);
    if (byKind != 0) {
      return byKind;
    }
    final byKey = switch (sort) {
      'name' => _key(a._name).compareTo(_key(b._name)),
      'recent' => b._updatedAt.compareTo(a._updatedAt),
      _ => (b._current?.bytes.length ?? 0) - (a._current?.bytes.length ?? 0),
    };
    return byKey != 0 ? byKey : a.id.compareTo(b.id);
  };

  ApiNode _node(FakeNode n, {List<ApiNodeRef>? ancestors, ApiFile? file}) {
    final v = n._current;
    return ApiNode(
      id: n.id,
      spaceId: n.spaceId,
      parentId: n._parentId,
      kind: n._folder ? ApiNodeKind.folder : ApiNodeKind.file,
      name: n._name,
      size: v?.bytes.length ?? 0,
      mime: v?.mime ?? '',
      currentVersionId: v?.id,
      createdBy: n.createdBy,
      createdAt: n.createdAt,
      updatedAt: n._updatedAt,
      trashedAt: n._trashedAt,
      ancestors: ancestors,
      file: file,
    );
  }

  /// The File of GET /v1/files/{id}, also each file of a children listing. Its content_url
  /// carries a new t token for viewer.
  ApiFile _file(FakeNode n, FakeAccount viewer) {
    final v = n._current!;
    final token = 'ct${++_tokens}';
    _grants[token] = (
      fileId: n.id,
      versionId: v.id,
      accountId: viewer.id,
      expiresAt: _server.now.add(contentUrlTtl),
    );
    final catalogue = _catalogueOf(n.spaceId);
    final tags = n._tags.entries.where((e) => !e.value.rejected).toList()
      ..sort((a, b) => a.key.compareTo(b.key));
    return ApiFile(
      id: n.id,
      spaceId: n.spaceId,
      parentId: n._parentId!,
      name: n._name,
      path: '/${_chain(n).skip(1).map((a) => a._name).join('/')}',
      size: v.bytes.length,
      mime: v.mime,
      sha256: v.sha256,
      versionId: v.id,
      versionNo: v.no,
      clientMtime: v.clientMTime,
      mediaKind: ApiMediaKind.values.where((k) => k.value == v.mediaKind).firstOrNull,
      category: v.category,
      createdBy: n.createdBy,
      createdAt: n.createdAt,
      updatedAt: n._updatedAt,
      favorite: _favorites[viewer.id]?.contains(n.id) ?? false,
      tags: [
        for (final MapEntry(:key, :value) in tags)
          ApiTag(
            name: catalogue[key]!,
            source: value.source == 'ai' ? ApiTagSource.ai : ApiTagSource.user,
          ),
      ],
      contentUrl: '/v1/files/${n.id}/content?t=$token',
      pipeline: v.pipeline,
      analysis: _server.insights.analysisFor(n.id),
      notesCount: _server.notes.countOf(n.id),
    );
  }

  // For the other parts of the fake (insights, notes).

  /// The node when it is in the caller's space; null for anything the caller cannot see.
  FakeNode? visibleTo(FakeCaller c, String id) => _visible(c, id);

  /// Every live file, of one space or of all.
  Iterable<FakeNode> liveFiles({String? spaceId}) => _nodes.values.where(
    (n) => n.kind == 'file' && !n.trashed && (spaceId == null || n.spaceId == spaceId),
  );

  /// The current version of a file: its id, and its category.
  String? versionOf(String fileId) => _nodes[fileId]?._current?.id;
  String? categoryOf(String fileId) => _nodes[fileId]?._current?.category;

  /// What the analysis does to the file: its category.
  void setCategory(String fileId, String? category) {
    final v = _nodes[fileId]?._current;
    if (v == null) {
      throw StateError('$fileId is not a file of the fake server');
    }
    v.category = category;
  }

  /// The File of GET /v1/files/{id} as viewer gets it (the search's hits carry it).
  ApiFile fileOf(FakeNode n, FakeAccount viewer) => _file(n, viewer);

  /// Whether folderId is above node, at any depth.
  bool isInside(FakeNode node, String folderId) =>
      _chain(node).any((a) => a.id == folderId && a.id != node.id);

  FakeNode? byId(String id) => _nodes[id];

  /// Bytes served as the content of a file is (ETag, one range, HEAD).
  FakeResponse serveBytes(
    FakeRequest r,
    Uint8List bytes, {
    required String etag,
    required Map<String, String> headers,
  }) => _serve(r, bytes, etag: etag, headers: headers, head: r.method == 'HEAD');

  FakeResponse? _taken(String parentId, String name) =>
      _liveChild(parentId, _key(name)) == null ? null : _nameConflict();

  FakeResponse? _notLiveFolder(FakeNode n) => n.trashed
      ? _nodeNotFound()
      : n._folder
      ? null
      : _notAFolder();

  FakeResponse? _notTrashRoot(FakeNode n) => !n.trashed
      ? FakeResponse.problem(409, 'not_trashed', detail: 'the item is not in the trash')
      : n._trashRootId != n.id
      ? FakeResponse.problem(
          409,
          'trashed_with_parent',
          detail: 'the item went to the trash with its folder: restore or purge the folder',
        )
      : null;
}

/// The key two names clash on. The server folds case after NFC; the fake lowercases.
String _key(String name) => name.toLowerCase();

/// name as the server accepts it, or null: not empty, "." or "..", at most 255 bytes, without "/"
/// or control characters.
String? _cleanName(String name) {
  if (name.isEmpty ||
      name == '.' ||
      name == '..' ||
      utf8.encode(name).length > _maxNameBytes ||
      name.contains('/') ||
      name.runes.any(_isControl)) {
    return null;
  }
  return name;
}

/// The trimmed tag, or null when it is empty, longer than 64 characters or holds a control
/// character.
String? _cleanTag(String name) {
  final tag = name.trim();
  final length = tag.runes.length;
  return length < 1 || length > _maxTagChars || tag.runes.any(_isControl) ? null : tag;
}

bool _isControl(int rune) => rune < 0x20 || (rune >= 0x7F && rune < 0xA0);

/// name with " (n)" before its extension (what follows the last dot, unless that dot starts the
/// name), the base shortened so that the result fits in 255 bytes.
String _numbered(String name, int n) {
  final suffix = ' ($n)';
  var base = name;
  var ext = '';
  final dot = name.lastIndexOf('.');
  if (dot > 0 && utf8.encode(name.substring(dot)).length + suffix.length < _maxNameBytes) {
    base = name.substring(0, dot);
    ext = name.substring(dot);
  }
  while (base.isNotEmpty && utf8.encode('$base$suffix$ext').length > _maxNameBytes) {
    base = String.fromCharCodes(base.runes.toList()..removeLast());
  }
  return '$base$suffix$ext';
}

/// The single range of a Range header over size bytes as (start, end), end included; (-1, -1)
/// when no byte of it is in the content (416 with Content-Range), (-2, -2) when it is malformed or
/// not in bytes (416 without).
(int, int) _byteRange(String header, int size) {
  const malformed = (-2, -2);
  if (!header.startsWith('bytes=')) {
    return malformed;
  }
  final spec = header.substring('bytes='.length).trim();
  final dash = spec.indexOf('-');
  if (dash < 0) {
    return malformed;
  }
  final from = spec.substring(0, dash).trim();
  final to = spec.substring(dash + 1).trim();
  if (from.isEmpty) {
    final suffix = int.tryParse(to);
    if (suffix == null || suffix < 0) {
      return malformed;
    }
    return suffix == 0 || size == 0 ? (-1, -1) : (size - min(suffix, size), size - 1);
  }
  final start = int.tryParse(from);
  if (start == null || start < 0) {
    return malformed;
  }
  if (start >= size) {
    return (-1, -1);
  }
  final end = to.isEmpty ? size - 1 : int.tryParse(to);
  if (end == null || end < start) {
    return malformed;
  }
  return (start, min(end, size - 1));
}

/// Whether an If-None-Match list holds `*` or etag, weakly compared.
bool _anyMatches(String? header, String etag) {
  String weak(String tag) => tag.startsWith('W/') ? tag.substring(2) : tag;
  return header != null &&
      header.split(',').map((t) => t.trim()).any((t) => t == '*' || weak(t) == weak(etag));
}

FakeResponse _nodeNotFound() =>
    FakeResponse.problem(404, 'node_not_found', detail: 'no such file or folder');

FakeResponse _fileNotFound() => FakeResponse.problem(404, 'file_not_found', detail: 'no such file');

FakeResponse _versionNotFound() =>
    FakeResponse.problem(404, 'version_not_found', detail: 'no such version of this file');

FakeResponse _spaceNotFound() =>
    FakeResponse.problem(404, 'space_not_found', detail: 'no such space');

FakeResponse _nameConflict() => FakeResponse.problem(
  409,
  'name_conflict',
  detail: 'the folder already has an item with this name',
);

FakeResponse _notAFolder() =>
    FakeResponse.problem(422, 'not_a_folder', detail: 'the parent must be a folder');

FakeResponse _notAFile() =>
    FakeResponse.problem(422, 'not_a_file', detail: 'this works on files only');

FakeResponse _cannotModifyRoot() => FakeResponse.problem(
  422,
  'cannot_modify_root',
  detail: 'the root folder of a space cannot be changed',
);

FakeResponse _invalidName() => FakeResponse.problem(
  422,
  'invalid_name',
  detail: 'a name is 1 to 255 bytes, not . or .., without / or control characters',
);

FakeResponse _invalidTag() => FakeResponse.problem(
  422,
  'invalid_tag',
  detail: 'a tag has 1 to 64 characters and no control characters',
);

FakeResponse _invalidSort() =>
    FakeResponse.problem(422, 'invalid_sort', detail: 'sort must be name, recent or size');
