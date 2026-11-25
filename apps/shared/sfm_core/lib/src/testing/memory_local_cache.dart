// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:path/path.dart' as p;

import '../cache/download_files.dart';
import '../cache/local_cache.dart';

class _Download {
  _Download(this.path, this.size, this.lastAccess, this.order);
  final String path;
  final int size;
  DateTime lastAccess;
  final int order; // when it was first recorded: the tie-break of equal access times
}

/// A LocalCache in memory, with downloads on disk under downloadsDir: the same behaviour as
/// DriftLocalCache, for the tests of the apps.
class MemoryLocalCache implements LocalCache {
  MemoryLocalCache({
    required this._downloadsDir,
    int downloadsLimit = defaultDownloadsLimit,
    DateTime Function()? now,
  }) : _limit = downloadsLimit,
       _now = now ?? DateTime.now;

  final Directory _downloadsDir;
  final DateTime Function() _now;
  int _limit;
  int _order = 0;
  final Map<String, ServerRecord> _servers = {};
  final Map<(String, String), CachedEntry> _entries = {};
  final Map<(String, String, String), _Download> _downloads = {};
  final Map<String, (String, String)> _transfers = {}; // id → (server id, JSON); insertion order
  final Map<String, String> _settings = {};

  @override
  int get downloadsLimit => _limit;

  @override
  Future<List<ServerRecord>> servers() async => _servers.values.toList()
    ..sort((a, b) {
      final byUse = b.lastUsedAt.compareTo(a.lastUsedAt);
      return byUse != 0 ? byUse : (b.current ? 1 : 0) - (a.current ? 1 : 0);
    });

  @override
  Future<void> saveServer(ServerRecord server) async {
    if (server.current) {
      for (final MapEntry(:key, :value) in _servers.entries.toList()) {
        _servers[key] = value.copyWith(current: false);
      }
    }
    _servers[server.id] = server;
  }

  @override
  Future<void> removeServer(String id) async {
    _servers.remove(id);
    await clearServerData(id);
  }

  @override
  Future<void> clearServerData(String serverId) async {
    _entries.removeWhere((k, _) => k.$1 == serverId);
    _downloads.removeWhere((k, _) => k.$1 == serverId);
    _transfers.removeWhere((_, v) => v.$1 == serverId);
    final dir = Directory(p.join(_downloadsDir.path, serverId)); // every download of the server
    if (dir.existsSync()) {
      await dir.delete(recursive: true);
    }
  }

  @override
  Future<void> putEntry(String serverId, String key, String json) async =>
      _entries[(serverId, key)] = CachedEntry(json, _now());

  @override
  Future<CachedEntry?> entry(String serverId, String key) async => _entries[(serverId, key)];

  @override
  Future<String?> downloadedPath(String serverId, String fileId, String versionId) async {
    final key = (serverId, fileId, versionId);
    final download = _downloads[key];
    if (download == null) {
      return null;
    }
    if (!File(download.path).existsSync()) {
      _downloads.remove(key);
      return null;
    }
    download.lastAccess = _now();
    return download.path;
  }

  @override
  Future<String> downloadTarget(
    String serverId,
    String fileId,
    String versionId,
    String fileName,
  ) async {
    final dir = versionDirectory(_downloadsDir, serverId, fileId, versionId);
    return prepareTarget(dir, fileName);
  }

  @override
  Future<void> recordDownload(String serverId, String fileId, String versionId, int size) async {
    final key = (serverId, fileId, versionId);
    final path = downloadedFile(versionDirectory(_downloadsDir, serverId, fileId, versionId));
    _downloads[key] = _Download(path, size, _now(), _downloads[key]?.order ?? _order++);
    await _evict(keep: key);
  }

  @override
  Future<int> downloadsSize() async => _downloads.values.fold<int>(0, (sum, d) => sum + d.size);

  @override
  Future<void> setDownloadsLimit(int bytes) async {
    _limit = bytes;
    await _evict();
  }

  @override
  Future<void> clearDownloads() async {
    _downloads.clear();
    if (_downloadsDir.existsSync()) {
      await for (final entry in _downloadsDir.list()) {
        await entry.delete(recursive: true);
      }
    }
  }

  @override
  Future<void> saveTransfer(String serverId, String id, String json) async =>
      _transfers[id] = (serverId, json); // a key already there keeps its place

  @override
  Future<List<String>> transfers(String serverId) async => [
    for (final (server, json) in _transfers.values)
      if (server == serverId) json,
  ];

  @override
  Future<void> deleteTransfer(String id) async => _transfers.remove(id);

  @override
  Future<String?> setting(String key) async => _settings[key];

  @override
  Future<void> putSetting(String key, String value) async => _settings[key] = value;

  @override
  Future<void> close() async {}

  /// Deletes least recently used downloads, never keep, until the total fits the limit.
  Future<void> _evict({(String, String, String)? keep}) async {
    var total = await downloadsSize();
    final order = _downloads.entries.toList()
      ..sort((a, b) {
        final byAccess = a.value.lastAccess.compareTo(b.value.lastAccess);
        return byAccess != 0 ? byAccess : a.value.order.compareTo(b.value.order);
      });
    for (final MapEntry(:key, value: download) in order) {
      if (total <= _limit) {
        break;
      }
      if (key == keep) {
        continue;
      }
      _downloads.remove(key);
      await deleteDownload(download.path);
      total -= download.size;
    }
  }
}
