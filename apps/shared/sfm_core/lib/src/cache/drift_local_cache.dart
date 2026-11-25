// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:drift/drift.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

import 'database.dart';
import 'download_files.dart';
import 'local_cache.dart';

/// The LocalCache of the apps: an SQLite database and a download directory.
class DriftLocalCache implements LocalCache {
  DriftLocalCache(
    this._db, {
    required this._downloadsDir,
    int downloadsLimit = defaultDownloadsLimit,
    DateTime Function()? now,
  }) : _limit = downloadsLimit,
       _now = now ?? DateTime.now;

  /// sfm.sqlite in the application documents directory; downloads under the application cache
  /// directory.
  static Future<DriftLocalCache> open() async {
    final cache = await getApplicationCacheDirectory();
    return DriftLocalCache(
      SfmDatabase.open(),
      downloadsDir: Directory(p.join(cache.path, 'downloads')),
    );
  }

  final SfmDatabase _db;
  final Directory _downloadsDir;
  final DateTime Function() _now;
  int _limit;

  @override
  int get downloadsLimit => _limit;

  @override
  Future<List<ServerRecord>> servers() async {
    final rows =
        await (_db.select(_db.servers)..orderBy([
              (t) => OrderingTerm.desc(t.lastUsedAt),
              (t) => OrderingTerm.desc(t.current),
            ]))
            .get();
    return [
      for (final r in rows)
        ServerRecord(
          id: r.id,
          baseUrl: Uri.parse(r.baseUrl),
          name: r.name,
          instanceId: r.instanceId,
          lastUsedAt: r.lastUsedAt.toUtc(),
          current: r.current,
        ),
    ];
  }

  @override
  Future<void> saveServer(ServerRecord server) => _db.transaction(() async {
    if (server.current) {
      await _db.update(_db.servers).write(const ServersCompanion(current: Value(false)));
    }
    await _db
        .into(_db.servers)
        .insertOnConflictUpdate(
          ServersCompanion.insert(
            id: server.id,
            baseUrl: server.baseUrl.toString(),
            name: server.name,
            instanceId: Value(server.instanceId),
            lastUsedAt: server.lastUsedAt,
            current: Value(server.current),
          ),
        );
  });

  @override
  Future<void> removeServer(String id) async {
    await (_db.delete(_db.servers)..where((t) => t.id.equals(id))).go();
    await clearServerData(id);
  }

  @override
  Future<void> clearServerData(String serverId) async {
    await _db.transaction(() async {
      await (_db.delete(_db.cachedEntries)..where((t) => t.serverId.equals(serverId))).go();
      await (_db.delete(_db.downloads)..where((t) => t.serverId.equals(serverId))).go();
      await (_db.delete(_db.transfers)..where((t) => t.serverId.equals(serverId))).go();
    });
    final dir = Directory(p.join(_downloadsDir.path, serverId)); // every download of the server
    if (dir.existsSync()) {
      await dir.delete(recursive: true);
    }
  }

  @override
  Future<void> putEntry(String serverId, String key, String json) => _db
      .into(_db.cachedEntries)
      .insertOnConflictUpdate(
        CachedEntriesCompanion.insert(serverId: serverId, key: key, json: json, savedAt: _now()),
      );

  @override
  Future<CachedEntry?> entry(String serverId, String key) async {
    final row = await (_db.select(
      _db.cachedEntries,
    )..where((t) => t.serverId.equals(serverId) & t.key.equals(key))).getSingleOrNull();
    return row == null ? null : CachedEntry(row.json, row.savedAt.toUtc());
  }

  @override
  Future<String?> downloadedPath(String serverId, String fileId, String versionId) async {
    final row = await _download(serverId, fileId, versionId).getSingleOrNull();
    if (row == null) {
      return null;
    }
    if (!File(row.path).existsSync()) {
      await _download(serverId, fileId, versionId).go();
      return null;
    }
    await _download(
      serverId,
      fileId,
      versionId,
    ).write(DownloadsCompanion(lastAccess: Value(_now())));
    return row.path;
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
    await _db
        .into(_db.downloads)
        .insertOnConflictUpdate(
          DownloadsCompanion.insert(
            serverId: serverId,
            fileId: fileId,
            versionId: versionId,
            path: path,
            size: size,
            lastAccess: _now(),
          ),
        );
    await _evict(keep: key);
  }

  @override
  Future<int> downloadsSize() async {
    final total = _db.downloads.size.sum();
    final row = await (_db.selectOnly(_db.downloads)..addColumns([total])).getSingle();
    return row.read(total) ?? 0;
  }

  @override
  Future<void> setDownloadsLimit(int bytes) async {
    _limit = bytes;
    await _evict();
  }

  @override
  Future<void> clearDownloads() async {
    await _db.delete(_db.downloads).go();
    if (_downloadsDir.existsSync()) {
      await for (final entry in _downloadsDir.list()) {
        await entry.delete(recursive: true);
      }
    }
  }

  @override
  Future<void> saveTransfer(String serverId, String id, String json) => _db
      .into(_db.transfers)
      .insertOnConflictUpdate(
        // An upsert keeps the row, and with it the rowid that orders transfers().
        TransfersCompanion.insert(id: id, serverId: serverId, json: json, updatedAt: _now()),
      );

  @override
  Future<List<String>> transfers(String serverId) async {
    final rows =
        await (_db.select(_db.transfers)
              ..where((t) => t.serverId.equals(serverId))
              ..orderBy([(t) => OrderingTerm.asc(t.rowId)]))
            .get();
    return [for (final r in rows) r.json];
  }

  @override
  Future<void> deleteTransfer(String id) =>
      (_db.delete(_db.transfers)..where((t) => t.id.equals(id))).go();

  @override
  Future<String?> setting(String key) async =>
      (await (_db.select(_db.settings)..where((t) => t.key.equals(key))).getSingleOrNull())?.value;

  @override
  Future<void> putSetting(String key, String value) => _db
      .into(_db.settings)
      .insertOnConflictUpdate(SettingsCompanion.insert(key: key, value: value));

  @override
  Future<void> close() => _db.close();

  /// Deletes least recently used downloads, never keep, until the total fits the limit.
  Future<void> _evict({(String, String, String)? keep}) async {
    var total = await downloadsSize();
    if (total <= _limit) {
      return;
    }
    final rows = await (_db.select(
      _db.downloads,
    )..orderBy([(t) => OrderingTerm.asc(t.lastAccess), (t) => OrderingTerm.asc(t.rowId)])).get();
    for (final row in rows) {
      if (total <= _limit) {
        break;
      }
      if ((row.serverId, row.fileId, row.versionId) == keep) {
        continue;
      }
      await _download(row.serverId, row.fileId, row.versionId).go();
      await deleteDownload(row.path);
      total -= row.size;
    }
  }

  _DownloadQuery _download(String serverId, String fileId, String versionId) => _DownloadQuery(
    _db,
    (t) => t.serverId.equals(serverId) & t.fileId.equals(fileId) & t.versionId.equals(versionId),
  );
}

/// Select, update and delete of one download row.
class _DownloadQuery {
  _DownloadQuery(this._db, this._where);

  final SfmDatabase _db;
  final Expression<bool> Function($DownloadsTable t) _where;

  Future<DownloadRow?> getSingleOrNull() =>
      (_db.select(_db.downloads)..where(_where)).getSingleOrNull();

  Future<void> write(DownloadsCompanion values) =>
      (_db.update(_db.downloads)..where(_where)).write(values);

  Future<void> go() => (_db.delete(_db.downloads)..where(_where)).go();
}
