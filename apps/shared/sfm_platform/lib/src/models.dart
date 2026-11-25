// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// The values sfm_platform works with. Each is immutable, with ==, hashCode and toString over every
// field; dates compare by instant, whatever their time zone.

bool _sameItems<T>(List<T> a, List<T> b) {
  if (a.length != b.length) {
    return false;
  }
  for (var i = 0; i < a.length; i++) {
    if (a[i] != b[i]) {
      return false;
    }
  }
  return true;
}

String _instant(DateTime time) => time.toUtc().toIso8601String();

/// A file on the local disk, described for upload.
class LocalFile {
  const LocalFile({
    required this.path,
    required this.name,
    required this.size,
    required this.modified,
    this.mimeType,
  });

  final String path;
  final String name;
  final int size;
  final DateTime modified;
  final String? mimeType;

  @override
  bool operator ==(Object other) =>
      other is LocalFile &&
      other.path == path &&
      other.name == name &&
      other.size == size &&
      other.modified.millisecondsSinceEpoch == modified.millisecondsSinceEpoch &&
      other.mimeType == mimeType;

  @override
  int get hashCode => Object.hash(path, name, size, modified.millisecondsSinceEpoch, mimeType);

  @override
  String toString() =>
      'LocalFile(path: $path, name: $name, size: $size, modified: ${_instant(modified)}, '
      'mimeType: $mimeType)';
}

/// One entry of a walked folder. [relativePath] uses '/' on every platform.
class FolderEntry {
  const FolderEntry({
    required this.relativePath,
    required this.isDirectory,
    required this.size,
    required this.modified,
  });

  final String relativePath;
  final bool isDirectory;
  final int size; // 0 for directories
  final DateTime modified;

  @override
  bool operator ==(Object other) =>
      other is FolderEntry &&
      other.relativePath == relativePath &&
      other.isDirectory == isDirectory &&
      other.size == size &&
      other.modified.millisecondsSinceEpoch == modified.millisecondsSinceEpoch;

  @override
  int get hashCode => Object.hash(relativePath, isDirectory, size, modified.millisecondsSinceEpoch);

  @override
  String toString() =>
      'FolderEntry(relativePath: $relativePath, isDirectory: $isDirectory, size: $size, '
      'modified: ${_instant(modified)})';
}

/// A folder walked once. Every directory comes before its contents; [skipped] counts
/// symbolic links and entries that could not be read.
class FolderScan {
  const FolderScan({
    required this.path,
    required this.name,
    required this.entries,
    required this.skipped,
  });

  final String path;
  final String name;
  final List<FolderEntry> entries;
  final int skipped;

  @override
  bool operator ==(Object other) =>
      other is FolderScan &&
      other.path == path &&
      other.name == name &&
      _sameItems(other.entries, entries) &&
      other.skipped == skipped;

  @override
  int get hashCode => Object.hash(path, name, Object.hashAll(entries), skipped);

  @override
  String toString() => 'FolderScan(path: $path, name: $name, entries: $entries, skipped: $skipped)';
}

/// Something handed to the app from outside: shared or dropped files and folders, or text.
sealed class ShareItem {
  const ShareItem();
}

final class ShareFile extends ShareItem {
  const ShareFile(this.file);

  final LocalFile file;

  @override
  bool operator ==(Object other) => other is ShareFile && other.file == file;

  @override
  int get hashCode => Object.hash(ShareFile, file);

  @override
  String toString() => 'ShareFile($file)';
}

final class ShareFolder extends ShareItem {
  const ShareFolder(this.folder);

  final FolderScan folder;

  @override
  bool operator ==(Object other) => other is ShareFolder && other.folder == folder;

  @override
  int get hashCode => Object.hash(ShareFolder, folder);

  @override
  String toString() => 'ShareFolder($folder)';
}

final class ShareText extends ShareItem {
  const ShareText(this.text);

  final String text;

  @override
  bool operator ==(Object other) => other is ShareText && other.text == text;

  @override
  int get hashCode => Object.hash(ShareText, text);

  @override
  String toString() => 'ShareText($text)';
}

/// An upload whose tus resource already exists: [uploadUrl] is its credential.
class UploadJob {
  const UploadJob({
    required this.id,
    required this.localPath,
    required this.uploadUrl,
    required this.size,
    required this.offset,
    required this.displayName,
  });

  final String id;
  final String localPath;
  final Uri uploadUrl;
  final int size;
  final int offset; // bytes the server already has
  final String displayName;

  @override
  bool operator ==(Object other) =>
      other is UploadJob &&
      other.id == id &&
      other.localPath == localPath &&
      other.uploadUrl == uploadUrl &&
      other.size == size &&
      other.offset == offset &&
      other.displayName == displayName;

  @override
  int get hashCode => Object.hash(id, localPath, uploadUrl, size, offset, displayName);

  // The upload URL is its credential: it is never written out.
  @override
  String toString() =>
      'UploadJob(id: $id, localPath: $localPath, size: $size, offset: $offset, '
      'displayName: $displayName)';
}

class DownloadJob {
  const DownloadJob({
    required this.id,
    required this.url,
    required this.destinationPath,
    required this.displayName,
  });

  final String id;
  final Uri url; // signed content URL
  final String destinationPath;
  final String displayName;

  @override
  bool operator ==(Object other) =>
      other is DownloadJob &&
      other.id == id &&
      other.url == url &&
      other.destinationPath == destinationPath &&
      other.displayName == displayName;

  @override
  int get hashCode => Object.hash(id, url, destinationPath, displayName);

  // The signed URL is a credential too: it is never written out.
  @override
  String toString() =>
      'DownloadJob(id: $id, destinationPath: $destinationPath, displayName: $displayName)';
}

enum TransferPhase { queued, running, completed, failed, canceled }

class TransferProgress {
  const TransferProgress({
    required this.id,
    required this.phase,
    required this.bytesDone,
    required this.bytesTotal,
    this.errorCode,
    this.fileId,
  });

  final String id;
  final TransferPhase phase;
  final int bytesDone;
  final int bytesTotal; // -1 when unknown
  final String? errorCode; // set when phase is failed
  final String? fileId; // Sfm-File-Id of a completed upload

  @override
  bool operator ==(Object other) =>
      other is TransferProgress &&
      other.id == id &&
      other.phase == phase &&
      other.bytesDone == bytesDone &&
      other.bytesTotal == bytesTotal &&
      other.errorCode == errorCode &&
      other.fileId == fileId;

  @override
  int get hashCode => Object.hash(id, phase, bytesDone, bytesTotal, errorCode, fileId);

  @override
  String toString() =>
      'TransferProgress(id: $id, phase: ${phase.name}, bytesDone: $bytesDone, '
      'bytesTotal: $bytesTotal, errorCode: $errorCode, fileId: $fileId)';
}

class NotificationRequest {
  const NotificationRequest({required this.id, required this.title, required this.body});

  final String id;
  final String title;
  final String body;

  @override
  bool operator ==(Object other) =>
      other is NotificationRequest && other.id == id && other.title == title && other.body == body;

  @override
  int get hashCode => Object.hash(id, title, body);

  @override
  String toString() => 'NotificationRequest(id: $id, title: $title, body: $body)';
}
