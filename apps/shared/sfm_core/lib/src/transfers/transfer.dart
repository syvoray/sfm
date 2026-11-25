// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import '../value.dart';

enum TransferKind { upload, download }

enum TransferStatus { queued, running, paused, completed, failed, canceled }

const _keep = Object(); // copyWith: leave the field as it is

/// An upload or a download the app keeps track of, saved in the local cache as JSON.
class Transfer {
  const Transfer({
    required this.id,
    required this.kind,
    required this.status,
    required this.name,
    required this.localPath,
    required this.bytesDone,
    required this.bytesTotal,
    required this.createdAt,
    this.parentId,
    this.fileId,
    this.versionId,
    this.uploadUrl,
    this.clientMTime,
    this.onConflict = 'version',
    this.attempts = 0,
    this.errorCode,
    this.toCache = false,
    this.temporarySource = false,
  });

  factory Transfer.fromJson(Map<String, Object?> json) {
    DateTime? date(String key) => switch (json[key]) {
      final String s => DateTime.parse(s).toUtc(),
      _ => null,
    };
    final url = json['upload_url'];
    return Transfer(
      id: json['id']! as String,
      kind: TransferKind.values.byName(json['kind']! as String),
      status: TransferStatus.values.byName(json['status']! as String),
      name: json['name']! as String,
      localPath: json['local_path']! as String,
      bytesDone: json['bytes_done']! as int,
      bytesTotal: json['bytes_total']! as int,
      createdAt: date('created_at')!,
      parentId: json['parent_id'] as String?,
      fileId: json['file_id'] as String?,
      versionId: json['version_id'] as String?,
      uploadUrl: url is String ? Uri.parse(url) : null,
      clientMTime: date('client_mtime'),
      onConflict: json['on_conflict'] as String? ?? 'version',
      attempts: json['attempts'] as int? ?? 0,
      errorCode: json['error_code'] as String?,
      toCache: json['to_cache'] as bool? ?? false,
      temporarySource: json['temporary_source'] as bool? ?? false,
    );
  }

  final String id;
  final TransferKind kind;
  final TransferStatus status;
  final String name;
  final String localPath; // source of an upload, destination of a download
  final int bytesDone;
  final int bytesTotal;
  final DateTime createdAt;
  final String? parentId; // upload target folder
  final String? fileId; // the file an upload created, or the one being downloaded
  final String? versionId;
  final Uri? uploadUrl; // the tus URL once created: the upload's credential
  final DateTime? clientMTime;
  final String onConflict;
  final int attempts; // tries in a row that moved no byte
  final String? errorCode;
  final bool toCache; // a download into the local cache, recorded there when it finishes
  final bool temporarySource; // an upload of a copy made for the pick, deleted when it ends

  bool get finished => status == TransferStatus.completed || status == TransferStatus.canceled;

  /// Failed and worth another try: not an upload whose folder could not be made (it has no
  /// parent, and only uploading the folder again can make one).
  bool get canRetry =>
      status == TransferStatus.failed && (kind == TransferKind.download || parentId != null);

  Map<String, Object?> toJson() => {
    'id': id,
    'kind': kind.name,
    'status': status.name,
    'name': name,
    'local_path': localPath,
    'bytes_done': bytesDone,
    'bytes_total': bytesTotal,
    'created_at': createdAt.toUtc().toIso8601String(),
    'parent_id': parentId,
    'file_id': fileId,
    'version_id': versionId,
    'upload_url': uploadUrl?.toString(),
    'client_mtime': clientMTime?.toUtc().toIso8601String(),
    'on_conflict': onConflict,
    'attempts': attempts,
    'error_code': errorCode,
    'to_cache': toCache,
    'temporary_source': temporarySource,
  };

  /// The nullable fields take null to clear them.
  Transfer copyWith({
    TransferStatus? status,
    String? name,
    String? localPath,
    int? bytesDone,
    int? bytesTotal,
    Object? parentId = _keep,
    Object? fileId = _keep,
    Object? versionId = _keep,
    Object? uploadUrl = _keep,
    Object? clientMTime = _keep,
    String? onConflict,
    int? attempts,
    Object? errorCode = _keep,
  }) => Transfer(
    id: id,
    kind: kind,
    status: status ?? this.status,
    name: name ?? this.name,
    localPath: localPath ?? this.localPath,
    bytesDone: bytesDone ?? this.bytesDone,
    bytesTotal: bytesTotal ?? this.bytesTotal,
    createdAt: createdAt,
    parentId: identical(parentId, _keep) ? this.parentId : parentId as String?,
    fileId: identical(fileId, _keep) ? this.fileId : fileId as String?,
    versionId: identical(versionId, _keep) ? this.versionId : versionId as String?,
    uploadUrl: identical(uploadUrl, _keep) ? this.uploadUrl : uploadUrl as Uri?,
    clientMTime: identical(clientMTime, _keep) ? this.clientMTime : clientMTime as DateTime?,
    onConflict: onConflict ?? this.onConflict,
    attempts: attempts ?? this.attempts,
    errorCode: identical(errorCode, _keep) ? this.errorCode : errorCode as String?,
    toCache: toCache,
    temporarySource: temporarySource,
  );

  Map<String, Object?> get _fields => {
    ...toJson(),
    'created_at': createdAt,
    'client_mtime': clientMTime,
  };

  @override
  bool operator ==(Object other) => other is Transfer && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('Transfer', _fields);
}
