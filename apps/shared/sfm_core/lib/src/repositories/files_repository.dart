// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:convert';
import 'dart:typed_data';

import 'package:sfm_api/sfm_api.dart';

import '../cache/local_cache.dart';
import '../mapping.dart';
import '../models.dart';
import '../value.dart';
import 'fresh.dart';

/// A listing of files across folders.
class SfmFileQuery {
  const SfmFileQuery({
    this.mediaKind,
    this.favorite = false,
    this.tag,
    this.sort = SfmFileSort.recent,
  });

  final SfmMediaKind? mediaKind;
  final bool favorite;
  final String? tag;
  final SfmFileSort sort;

  /// `files:<kind or any>:<favorite>:<tag>:<sort>`.
  String get cacheKey => 'files:${mediaKind?.name ?? 'any'}:$favorite:${tag ?? ''}:${sort.name}';

  Map<String, Object?> get _fields => {
    'mediaKind': mediaKind,
    'favorite': favorite,
    'tag': tag,
    'sort': sort,
  };

  @override
  bool operator ==(Object other) => other is SfmFileQuery && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('SfmFileQuery', _fields);
}

/// Files of one server: listings and metadata (cached for offline use), versions, favorites,
/// thumbnails and content.
class FilesRepository {
  FilesRepository({required this._api, required this._cache, required this._serverId});

  static const _thumbnailsKept = 200;

  final SfmApi _api;
  final LocalCache _cache;
  final String _serverId;
  final Map<(String, String?, int), Uint8List> _thumbnails = {}; // least recently used first

  /// First page only goes to the cache, under the query's key.
  Future<Fresh<SfmPage<SfmFile>>> list(SfmFileQuery query, {String? cursor}) => freshOrCached(
    cache: _cache,
    serverId: _serverId,
    key: cursor == null ? query.cacheKey : null,
    fetch: () => _api.files.list(
      mediaKind: query.mediaKind == null ? null : mediaKindToApi(query.mediaKind!),
      tag: query.tag,
      favorite: query.favorite ? true : null,
      sort: fileSortToApi(query.sort),
      cursor: cursor,
    ),
    fromApi: (page) => filePageFromApi(page, _api.baseUrl),
    fromJson: (json) => filePageFromJson(json, _api.baseUrl),
  );

  /// Cache key `file:<id>`.
  Future<Fresh<SfmFile>> file(String id) => freshOrCached(
    cache: _cache,
    serverId: _serverId,
    key: 'file:$id',
    fetch: () => _api.files.file(id),
    fromApi: (f) => fileFromApi(f, _api.baseUrl),
    fromJson: (json) => fileFromJson(json, _api.baseUrl),
  );

  Future<List<SfmVersion>> versions(String id) async => [
    for (final v in await _api.files.versions(id)) versionFromApi(v),
  ];

  Future<SfmFile> restoreVersion(String fileId, String versionId) async =>
      fileFromApi(await _api.files.restoreVersion(fileId, versionId), _api.baseUrl);

  Future<void> setFavorite(String fileId, bool favorite) =>
      _api.files.setFavorite(fileId, favorite);

  /// Thumbnail bytes, kept in memory (at most 200) per node, version and size; null when there
  /// is none (not kept: the server may make one later).
  Future<Uint8List?> thumbnail(String nodeId, {String? versionId, int size = 256}) async {
    final key = (nodeId, versionId, size);
    final kept = _thumbnails.remove(key);
    if (kept != null) {
      return _thumbnails[key] = kept; // now the most recently used
    }
    final bytes = await _api.files.thumbnail(nodeId, size: size);
    if (bytes != null) {
      _thumbnails[key] = bytes;
      if (_thumbnails.length > _thumbnailsKept) {
        _thumbnails.remove(_thumbnails.keys.first);
      }
    }
    return bytes;
  }

  /// The first maxBytes of the file as text (UTF-8; malformed bytes replaced) and whether it was
  /// cut.
  Future<({String text, bool truncated})> previewText(
    SfmFile file, {
    int maxBytes = 1048576,
  }) async {
    final bytes = await _withFreshUrl(file, (url) => _api.files.readRange(url, length: maxBytes));
    return (text: utf8.decode(bytes, allowMalformed: true), truncated: file.size > maxBytes);
  }

  /// A local copy of the current version: the cached download, or a new one recorded in the
  /// cache. A part left by an interrupted download is continued.
  Future<String> localCopy(
    SfmFile file, {
    void Function(int received, int total)? onProgress,
  }) async {
    final cached = await _cache.downloadedPath(_serverId, file.id, file.versionId);
    if (cached != null) {
      return cached;
    }
    final target = await _cache.downloadTarget(_serverId, file.id, file.versionId, file.name);
    await _withFreshUrl(
      file,
      (url) => _api.files.downloadTo(url, target, etag: file.sha256, onProgress: onProgress),
    );
    await _cache.recordDownload(_serverId, file.id, file.versionId, file.size);
    return target;
  }

  /// Runs use with the file's signed URL; when that has expired (401, after 6 h), fetches the file
  /// again and runs use once more with the new URL.
  Future<R> _withFreshUrl<R>(SfmFile file, Future<R> Function(Uri url) use) async {
    try {
      return await use(file.contentUrl);
    } on SfmApiException catch (e) {
      if (e.kind != SfmErrorKind.unauthenticated) {
        rethrow;
      }
      return use(fileFromApi(await _api.files.file(file.id), _api.baseUrl).contentUrl);
    }
  }
}
