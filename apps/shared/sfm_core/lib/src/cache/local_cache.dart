// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import '../value.dart';

const int defaultDownloadsLimit = 1073741824; // 1 GiB

/// A server this device knows.
class ServerRecord {
  const ServerRecord({
    required this.id,
    required this.baseUrl,
    required this.name,
    this.instanceId,
    required this.lastUsedAt,
    this.current = false,
  });

  final String id; // made on this device when the server is added
  final Uri baseUrl;
  final String name;
  final String? instanceId; // instance_id from server-info
  final DateTime lastUsedAt;
  final bool current;

  ServerRecord copyWith({
    Uri? baseUrl,
    String? name,
    String? instanceId,
    DateTime? lastUsedAt,
    bool? current,
  }) => ServerRecord(
    id: id,
    baseUrl: baseUrl ?? this.baseUrl,
    name: name ?? this.name,
    instanceId: instanceId ?? this.instanceId,
    lastUsedAt: lastUsedAt ?? this.lastUsedAt,
    current: current ?? this.current,
  );

  Map<String, Object?> get _fields => {
    'id': id,
    'baseUrl': baseUrl,
    'name': name,
    'instanceId': instanceId,
    'lastUsedAt': lastUsedAt,
    'current': current,
  };

  @override
  bool operator ==(Object other) => other is ServerRecord && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('ServerRecord', _fields);
}

/// The JSON kept under a key and when it was saved.
class CachedEntry {
  const CachedEntry(this.json, this.savedAt);

  final String json;
  final DateTime savedAt;

  Map<String, Object?> get _fields => {'json': json, 'savedAt': savedAt};

  @override
  bool operator ==(Object other) => other is CachedEntry && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('CachedEntry', _fields);
}

/// What the app keeps on the device: servers, the JSON of lists and metadata already seen,
/// downloaded files (with a size limit, least recently used first out), transfers and settings.
abstract interface class LocalCache {
  /// Most recently used first; at the same moment, the current one first.
  Future<List<ServerRecord>> servers();

  /// Insert or replace; current: true clears it on every other.
  Future<void> saveServer(ServerRecord server);

  /// Also its entries, downloads (files deleted) and transfers.
  Future<void> removeServer(String id);

  /// The server's entries, downloads (files deleted) and transfers; the server itself stays.
  Future<void> clearServerData(String serverId);

  Future<void> putEntry(String serverId, String key, String json);
  Future<CachedEntry?> entry(String serverId, String key);

  /// The cached copy of one file version, or null. Touching it makes it most recently used;
  /// a record whose file disappeared is dropped and reads as null.
  Future<String?> downloadedPath(String serverId, String fileId, String versionId);

  /// Where to write that version: `<downloadsDir>/<serverId>/<fileId>/<versionId>/<fileName>`,
  /// directories created.
  Future<String> downloadTarget(String serverId, String fileId, String versionId, String fileName);

  /// Registers a finished download and then deletes least recently used ones until the total fits
  /// the limit. The download just recorded is never the one evicted.
  Future<void> recordDownload(String serverId, String fileId, String versionId, int size);

  Future<int> downloadsSize();
  int get downloadsLimit;

  /// Evicts at once when needed.
  Future<void> setDownloadsLimit(int bytes);

  Future<void> clearDownloads();

  Future<void> saveTransfer(String serverId, String id, String json);

  /// JSON documents, oldest first.
  Future<List<String>> transfers(String serverId);

  Future<void> deleteTransfer(String id);
  Future<String?> setting(String key);
  Future<void> putSetting(String key, String value);
  Future<void> close();
}
