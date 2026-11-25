// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'ai_models.dart';
import 'value.dart';

enum SfmNodeKind { folder, file }

enum SfmMediaKind { document, image, audio, video, archive, code, data, other }

enum SfmTagSource { user, ai }

enum SfmUserRole { admin, user }

enum SfmNodeSort { name, recent, size }

enum SfmFileSort { recent, name, size }

enum SfmPipelineStatus { processing, ready, partial }

/// A folder on the way from a space root to a node.
class SfmNodeRef {
  const SfmNodeRef({required this.id, required this.name});

  final String id;
  final String name; // empty for a space root

  Map<String, Object?> get _fields => {'id': id, 'name': name};

  @override
  bool operator ==(Object other) => other is SfmNodeRef && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('SfmNodeRef', _fields);
}

/// A folder or a file.
class SfmNode {
  const SfmNode({
    required this.id,
    required this.spaceId,
    this.parentId,
    required this.kind,
    required this.name,
    required this.size,
    required this.mime,
    this.currentVersionId,
    required this.createdAt,
    required this.updatedAt,
    this.trashedAt,
    this.ancestors = const [],
    this.file,
  });

  final String id;
  final String spaceId;
  final String? parentId; // null only for a space root
  final SfmNodeKind kind;
  final String name;
  final int size; // bytes of the current version; 0 for folders
  final String mime; // empty for folders
  final String? currentVersionId;
  final DateTime createdAt;
  final DateTime updatedAt;
  final DateTime? trashedAt;
  final List<SfmNodeRef> ancestors; // from the space root to the parent; empty when not asked for

  /// A file in a folder listing (P02 part A): pipeline, tags, favorite; null elsewhere.
  final SfmFile? file;

  bool get isFolder => kind == SfmNodeKind.folder;

  Map<String, Object?> get _fields => {
    'id': id,
    'spaceId': spaceId,
    'parentId': parentId,
    'kind': kind,
    'name': name,
    'size': size,
    'mime': mime,
    'currentVersionId': currentVersionId,
    'createdAt': createdAt,
    'updatedAt': updatedAt,
    'trashedAt': trashedAt,
    'ancestors': ancestors,
    'file': file,
  };

  @override
  bool operator ==(Object other) => other is SfmNode && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('SfmNode', _fields);
}

class SfmTag {
  const SfmTag({required this.name, required this.source});

  final String name;
  final SfmTagSource source;

  Map<String, Object?> get _fields => {'name': name, 'source': source};

  @override
  bool operator ==(Object other) => other is SfmTag && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('SfmTag', _fields);
}

/// A tag of a space's catalogue with the number of live files that carry it.
class SfmTagCount {
  const SfmTagCount({required this.name, required this.files});

  final String name;
  final int files;

  Map<String, Object?> get _fields => {'name': name, 'files': files};

  @override
  bool operator ==(Object other) => other is SfmTagCount && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('SfmTagCount', _fields);
}

/// One stage of the ingestion pipeline for a file version.
class SfmPipelineStage {
  const SfmPipelineStage({required this.state, this.reason, required this.updatedAt});

  final String state; // the contract value: pending, running, done, failed, waiting_model, ...
  final String? reason; // why it waits, failed or was skipped, e.g. model:vision
  final DateTime updatedAt;

  Map<String, Object?> get _fields => {'state': state, 'reason': reason, 'updatedAt': updatedAt};

  @override
  bool operator ==(Object other) =>
      other is SfmPipelineStage && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('SfmPipelineStage', _fields);
}

/// Where the ingestion pipeline stands for a file's current version.
class SfmPipeline {
  const SfmPipeline({required this.versionId, required this.status, required this.stages});

  final String versionId;
  final SfmPipelineStatus? status; // null for a status this app does not know yet
  final Map<String, SfmPipelineStage> stages; // by stage name

  Map<String, Object?> get _fields => {'versionId': versionId, 'status': status, 'stages': stages};

  @override
  bool operator ==(Object other) => other is SfmPipeline && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('SfmPipeline', _fields);
}

/// A file with its current version.
class SfmFile {
  const SfmFile({
    required this.id,
    required this.spaceId,
    required this.parentId,
    required this.name,
    required this.path,
    required this.size,
    required this.mime,
    required this.sha256,
    required this.versionId,
    required this.versionNo,
    this.clientMTime,
    this.mediaKind,
    this.category,
    required this.createdAt,
    required this.updatedAt,
    required this.favorite,
    required this.tags,
    required this.contentUrl,
    this.pipeline,
    this.analysis,
    this.notesCount = 0,
  });

  final String id;
  final String spaceId;
  final String parentId;
  final String name;
  final String path; // e.g. /Documents/2023/contract.pdf
  final int size;
  final String mime;
  final String sha256;
  final String versionId;
  final int versionNo;
  final DateTime? clientMTime; // the modification time on the device the version came from
  final SfmMediaKind? mediaKind; // null until the probe ran
  final String? category; // a taxonomy key; null until the file was analysed
  final DateTime createdAt;
  final DateTime updatedAt;
  final bool favorite; // of the signed-in user
  final List<SfmTag> tags;

  /// Absolute and signed: usable without a token for a few hours.
  final Uri contentUrl;
  final SfmPipeline? pipeline;

  /// What the AI understood of the current version (P05); null until it was analysed.
  final SfmAnalysis? analysis;

  /// How many notes the file has (P05, contract §4.14).
  final int notesCount;

  Map<String, Object?> get _fields => {
    'id': id,
    'spaceId': spaceId,
    'parentId': parentId,
    'name': name,
    'path': path,
    'size': size,
    'mime': mime,
    'sha256': sha256,
    'versionId': versionId,
    'versionNo': versionNo,
    'clientMTime': clientMTime,
    'mediaKind': mediaKind,
    'category': category,
    'createdAt': createdAt,
    'updatedAt': updatedAt,
    'favorite': favorite,
    'tags': tags,
    'contentUrl': contentUrl,
    'pipeline': pipeline,
    'analysis': analysis,
    'notesCount': notesCount,
  };

  @override
  bool operator ==(Object other) => other is SfmFile && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('SfmFile', _fields);
}

/// A space the signed-in user is a member of.
class SfmSpace {
  const SfmSpace({
    required this.id,
    required this.kind,
    required this.name,
    required this.role,
    required this.rootId,
    required this.metadataLanguage,
  });

  final String id;
  final String kind; // the contract value: personal or shared
  final String name;
  final String role; // the signed-in user's, as the contract says it: owner, editor or viewer
  final String rootId;
  final String metadataLanguage; // BCP 47 tag of the language AI metadata is written in

  Map<String, Object?> get _fields => {
    'id': id,
    'kind': kind,
    'name': name,
    'role': role,
    'rootId': rootId,
    'metadataLanguage': metadataLanguage,
  };

  @override
  bool operator ==(Object other) => other is SfmSpace && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('SfmSpace', _fields);
}

class SfmUser {
  const SfmUser({
    required this.id,
    required this.email,
    required this.name,
    required this.role,
    required this.locale,
    required this.disabled,
    required this.createdAt,
  });

  final String id;
  final String email;
  final String name;
  final SfmUserRole role;
  final String locale;
  final bool disabled;
  final DateTime createdAt;

  bool get isAdmin => role == SfmUserRole.admin;

  Map<String, Object?> get _fields => {
    'id': id,
    'email': email,
    'name': name,
    'role': role,
    'locale': locale,
    'disabled': disabled,
    'createdAt': createdAt,
  };

  @override
  bool operator ==(Object other) => other is SfmUser && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('SfmUser', _fields);
}

/// A signed-in device of the user.
class SfmSession {
  const SfmSession({
    required this.id,
    required this.deviceName,
    required this.platform,
    required this.createdAt,
    required this.lastUsedAt,
    required this.expiresAt,
    required this.current,
  });

  final String id;
  final String deviceName;
  final String platform; // the contract value: android, ios, macos, windows, linux, cli or other
  final DateTime createdAt;
  final DateTime lastUsedAt;
  final DateTime expiresAt;
  final bool current; // the session of this app

  Map<String, Object?> get _fields => {
    'id': id,
    'deviceName': deviceName,
    'platform': platform,
    'createdAt': createdAt,
    'lastUsedAt': lastUsedAt,
    'expiresAt': expiresAt,
    'current': current,
  };

  @override
  bool operator ==(Object other) => other is SfmSession && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('SfmSession', _fields);
}

/// A stored version of a file.
class SfmVersion {
  const SfmVersion({
    required this.id,
    required this.versionNo,
    required this.size,
    required this.mime,
    required this.sha256,
    this.clientMTime,
    required this.device,
    required this.createdAt,
    required this.current,
  });

  final String id;
  final int versionNo;
  final int size;
  final String mime;
  final String sha256;
  final DateTime? clientMTime;
  final String device; // the name of the device that sent it; may be empty
  final DateTime createdAt;
  final bool current;

  Map<String, Object?> get _fields => {
    'id': id,
    'versionNo': versionNo,
    'size': size,
    'mime': mime,
    'sha256': sha256,
    'clientMTime': clientMTime,
    'device': device,
    'createdAt': createdAt,
    'current': current,
  };

  @override
  bool operator ==(Object other) => other is SfmVersion && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('SfmVersion', _fields);
}

/// What GET /v1/server-info announces.
class SfmServerInfo {
  const SfmServerInfo({
    required this.name,
    required this.version,
    required this.instanceId,
    required this.minClientVersion,
    required this.features,
    this.maxUploadBytes,
    this.noteMaxDuration,
  });

  final String name;
  final String version;
  final String instanceId;
  final String minClientVersion;
  final Set<String> features;
  final int? maxUploadBytes;

  /// The longest voice note the server takes (P05, contract §4.14); null when it does not say.
  final Duration? noteMaxDuration;

  Map<String, Object?> get _fields => {
    'name': name,
    'version': version,
    'instanceId': instanceId,
    'minClientVersion': minClientVersion,
    'features': features,
    'maxUploadBytes': maxUploadBytes,
    'noteMaxDuration': noteMaxDuration,
  };

  @override
  bool operator ==(Object other) => other is SfmServerInfo && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('SfmServerInfo', _fields);
}

/// One page of a listing and the cursor of the next; null on the last.
class SfmPage<T> {
  const SfmPage(this.items, this.nextCursor);

  final List<T> items;
  final String? nextCursor;

  Map<String, Object?> get _fields => {'items': items, 'nextCursor': nextCursor};

  @override
  bool operator ==(Object other) => other is SfmPage<T> && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('SfmPage', _fields);
}
