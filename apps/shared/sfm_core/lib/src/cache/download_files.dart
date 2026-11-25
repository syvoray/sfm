// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// The files of the download store, the same for every LocalCache.
library;

import 'dart:io';

import 'package:path/path.dart' as p;

/// `<root>/<serverId>/<fileId>/<versionId>`.
String versionDirectory(Directory root, String serverId, String fileId, String versionId) =>
    p.join(root.path, serverId, fileId, versionId);

/// Where to write a version as fileName: its directory created and emptied of a copy saved under
/// another name (a rename keeps the version, so the content is the same).
Future<String> prepareTarget(String directory, String fileName) async {
  final dir = await Directory(directory).create(recursive: true);
  final target = p.join(dir.path, safeFileName(fileName));
  await for (final entry in dir.list()) {
    if (entry.path != target) {
      await entry.delete(recursive: true);
    }
  }
  return target;
}

/// The file downloaded into a version directory: prepareTarget leaves one, and a directory
/// with none or several is a StateError.
String downloadedFile(String directory) {
  final dir = Directory(directory);
  final files = dir.existsSync() ? dir.listSync().whereType<File>().toList() : const <File>[];
  if (files.length != 1) {
    throw StateError('$directory holds ${files.length} files, not the one downloaded');
  }
  return files.single.path;
}

/// Deletes a downloaded file and its version directory once empty.
Future<void> deleteDownload(String path) async {
  final file = File(path);
  if (file.existsSync()) {
    await file.delete();
  }
  final dir = file.parent;
  if (dir.existsSync() && dir.listSync().isEmpty) {
    await dir.delete();
  }
}

/// A name every file system takes: no path separators, no characters Windows refuses, no
/// trailing dots or spaces; "file" when nothing is left.
String safeFileName(String name) {
  final cleaned = name
      .replaceAll(RegExp(r'[<>:"/\\|?*\x00-\x1F]'), '_')
      .replaceAll(RegExp(r'[. ]+$'), '');
  return cleaned.isEmpty ? 'file' : cleaned; // '.' and '..' end up empty
}
