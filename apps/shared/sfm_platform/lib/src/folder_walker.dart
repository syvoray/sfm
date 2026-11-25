// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:path/path.dart' as p;

import 'models.dart';

/// Names left out of a walk, at any depth: system clutter, never user content.
const junkNames = {
  '.DS_Store',
  '.localized',
  'Thumbs.db',
  'desktop.ini',
  '.Spotlight-V100',
  '.Trashes',
  '.fseventsd',
  r'$RECYCLE.BIN',
  'System Volume Information',
};

bool _isJunk(String name) => junkNames.contains(name) || name.startsWith('._');

/// Walks [rootPath] without following symbolic links. Junk (junkNames and names starting
/// with '._') is left out silently; links and entries that cannot be read are left out and
/// counted in FolderScan.skipped. Entries are sorted by relativePath.
Future<FolderScan> walkFolder(String rootPath) async {
  var skipped = 0;

  // One folder at a time; a folder that cannot be listed throws, and its parent leaves it out
  // whole.
  Future<List<FolderEntry>> walk(Directory folder) async {
    final found = <FolderEntry>[];
    await for (final entity in folder.list(followLinks: false)) {
      if (_isJunk(p.basename(entity.path))) {
        continue;
      }
      if (entity is Link) {
        skipped++;
        continue;
      }
      final relativePath = p.split(p.relative(entity.path, from: rootPath)).join('/');
      try {
        final stat = await entity.stat();
        if (stat.type == FileSystemEntityType.notFound) {
          // Listed but not readable (a folder without search permission), or gone since.
          skipped++;
          continue;
        }
        if (entity is Directory) {
          final inside = await walk(entity);
          found
            ..add(
              FolderEntry(
                relativePath: relativePath,
                isDirectory: true,
                size: 0,
                modified: stat.modified,
              ),
            )
            ..addAll(inside);
        } else {
          found.add(
            FolderEntry(
              relativePath: relativePath,
              isDirectory: false,
              size: stat.size,
              modified: stat.modified,
            ),
          );
        }
      } on FileSystemException {
        skipped++;
      }
    }
    return found;
  }

  // compareTo puts every folder before what it holds.
  final entries = await walk(Directory(rootPath))
    ..sort((a, b) => a.relativePath.compareTo(b.relativePath));
  return FolderScan(path: rootPath, name: p.basename(rootPath), entries: entries, skipped: skipped);
}

/// Reads name, size and modification time of one file; the server detects its type.
Future<LocalFile> describeFile(String path) async {
  final stat = await File(path).stat();
  if (stat.type == FileSystemEntityType.notFound) {
    // FileStat answers instead of throwing: size -1 and a 1970 date are no file to send.
    throw FileSystemException('cannot be read', path);
  }
  return LocalFile(path: path, name: p.basename(path), size: stat.size, modified: stat.modified);
}
