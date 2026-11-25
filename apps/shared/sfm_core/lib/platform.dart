// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// What the apps need from each platform (contract §6.2): P08 defines it, P10 implements it in
/// each platform project, P09 uses it. The block of the contract is kept word for word.
library;

import 'src/value.dart';

export 'src/platform/unsupported_background_transfers.dart' show UnsupportedBackgroundTransfers;

enum SfmPlatform { android, ios, macos, windows, linux }

class PlatformCapabilities {
  const PlatformCapabilities({
    required this.dragAndDrop,
    required this.folderUpload,
    required this.backgroundTransfers,
    required this.shareIntake,
    required this.revealInFileManager,
    required this.saveAs,
  });
  final bool dragAndDrop;
  final bool folderUpload;
  final bool backgroundTransfers;
  final bool shareIntake;
  final bool revealInFileManager;
  final bool saveAs;
}

abstract interface class PlatformServices {
  SfmPlatform get platform;
  PlatformCapabilities get capabilities;

  /// Files or text shared into the app, at launch or while it runs.
  Stream<List<IncomingShare>> get incomingShares;

  Future<List<PickedFile>> pickFiles({bool allowMultiple = true});

  /// Null when the platform cannot pick folders or the user cancelled.
  Future<PickedFolder?> pickFolder();

  /// Desktop "save as". Null on platforms without it or when cancelled.
  Future<String?> pickSaveLocation(String suggestedName);

  Future<void> openWith(String localPath);
  Future<void> revealInFileManager(String localPath);

  BackgroundTransfers get backgroundTransfers;

  /// Asks for the microphone when needed. False when the user refused.
  Future<bool> ensureMicrophonePermission();

  Future<void> notify(SfmNotification notification);
}

abstract interface class BackgroundTransfers {
  /// Uploads and downloads that keep going when the app is suspended, where the system allows it.
  Future<void> enqueueUpload(UploadTask task);
  Future<void> enqueueDownload(DownloadTask task);
  Stream<TransferUpdate> get updates;
  Future<void> cancel(String taskId);
}

// The types that cross the border with the platform projects (contract §6.2).

/// A file the user picked or shared, on this device.
class PickedFile {
  const PickedFile({
    required this.path,
    required this.name,
    required this.size,
    required this.modified,
    this.mimeType,
    this.temporary = false,
  });

  final String path;
  final String name;
  final int size;
  final DateTime modified;
  final String? mimeType;

  /// A copy the platform made for the pick, in the app's cache (Android's picker): the transfer
  /// manager deletes it once its upload is done or canceled.
  final bool temporary;

  Map<String, Object?> get _fields => {
    'path': path,
    'name': name,
    'size': size,
    'modified': modified,
    'mimeType': mimeType,
    'temporary': temporary,
  };

  @override
  bool operator ==(Object other) => other is PickedFile && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('PickedFile', _fields);
}

/// A file or folder inside a picked folder.
class PickedFolderEntry {
  const PickedFolderEntry({
    required this.relativePath,
    required this.isDirectory,
    required this.size,
    required this.modified,
  });

  final String relativePath; // '/' separators, from the picked folder
  final bool isDirectory;
  final int size;
  final DateTime modified;

  Map<String, Object?> get _fields => {
    'relativePath': relativePath,
    'isDirectory': isDirectory,
    'size': size,
    'modified': modified,
  };

  @override
  bool operator ==(Object other) =>
      other is PickedFolderEntry && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('PickedFolderEntry', _fields);
}

/// A folder the user picked, with what it holds: directories before their contents.
class PickedFolder {
  const PickedFolder({
    required this.path,
    required this.name,
    required this.entries,
    required this.skipped,
  });

  final String path;
  final String name;
  final List<PickedFolderEntry> entries;
  final int skipped; // entries that could not be read

  Map<String, Object?> get _fields => {
    'path': path,
    'name': name,
    'entries': entries,
    'skipped': skipped,
  };

  @override
  bool operator ==(Object other) => other is PickedFolder && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('PickedFolder', _fields);
}

/// Files or text handed to the app from outside: shared, or dropped on a desktop window.
sealed class IncomingShare {
  const IncomingShare();
}

final class IncomingFile extends IncomingShare {
  const IncomingFile(this.file);

  final PickedFile file;

  Map<String, Object?> get _fields => {'file': file};

  @override
  bool operator ==(Object other) => other is IncomingFile && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('IncomingFile', _fields);
}

final class IncomingFolder extends IncomingShare {
  const IncomingFolder(this.folder);

  final PickedFolder folder;

  Map<String, Object?> get _fields => {'folder': folder};

  @override
  bool operator ==(Object other) => other is IncomingFolder && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('IncomingFolder', _fields);
}

final class IncomingText extends IncomingShare {
  const IncomingText(this.text);

  final String text;

  Map<String, Object?> get _fields => {'text': text};

  @override
  bool operator ==(Object other) => other is IncomingText && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('IncomingText', _fields);
}

/// An upload the system carries on: the tus upload URL and the bytes the server has.
class UploadTask {
  const UploadTask({
    required this.id,
    required this.localPath,
    required this.uploadUrl,
    required this.size,
    required this.offset,
    required this.displayName,
  });

  final String id;
  final String localPath;
  final Uri uploadUrl; // holds the secret: no token is sent
  final int size;
  final int offset;
  final String displayName;

  Map<String, Object?> get _fields => {
    'id': id,
    'localPath': localPath,
    'uploadUrl': uploadUrl,
    'size': size,
    'offset': offset,
    'displayName': displayName,
  };

  @override
  bool operator ==(Object other) => other is UploadTask && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('UploadTask', _fields);
}

/// A download the system carries on, from a signed content URL.
class DownloadTask {
  const DownloadTask({
    required this.id,
    required this.url,
    required this.destinationPath,
    required this.displayName,
  });

  final String id;
  final Uri url;
  final String destinationPath;
  final String displayName;

  Map<String, Object?> get _fields => {
    'id': id,
    'url': url,
    'destinationPath': destinationPath,
    'displayName': displayName,
  };

  @override
  bool operator ==(Object other) => other is DownloadTask && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('DownloadTask', _fields);
}

enum TransferState { queued, running, completed, failed, canceled }

/// Where a background transfer stands.
class TransferUpdate {
  const TransferUpdate({
    required this.taskId,
    required this.state,
    required this.bytesDone,
    required this.bytesTotal,
    this.errorCode,
    this.fileId,
  });

  final String taskId;
  final TransferState state;
  final int bytesDone;
  final int bytesTotal;
  final String? errorCode;
  final String? fileId; // Sfm-File-Id once an upload became a file

  Map<String, Object?> get _fields => {
    'taskId': taskId,
    'state': state,
    'bytesDone': bytesDone,
    'bytesTotal': bytesTotal,
    'errorCode': errorCode,
    'fileId': fileId,
  };

  @override
  bool operator ==(Object other) => other is TransferUpdate && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('TransferUpdate', _fields);
}

/// A system notification.
class SfmNotification {
  const SfmNotification({required this.id, required this.title, required this.body});

  final String id;
  final String title;
  final String body;

  Map<String, Object?> get _fields => {'id': id, 'title': title, 'body': body};

  @override
  bool operator ==(Object other) => other is SfmNotification && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('SfmNotification', _fields);
}
