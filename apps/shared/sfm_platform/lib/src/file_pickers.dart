// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:file_selector/file_selector.dart' as file_selector;

import 'folder_walker.dart';
import 'models.dart';

/// The system's pickers, as paths described for upload.
class FilePickers {
  /// The defaults call file_selector: openFiles(), openFile(), getDirectoryPath() and
  /// getSaveLocation(suggestedName:), keeping only the paths.
  FilePickers({
    Future<List<String>> Function()? openFiles,
    Future<String?> Function()? openFile,
    Future<String?> Function()? directory,
    Future<String?> Function(String suggestedName)? saveLocation,
  }) : _openFiles = openFiles ?? _systemOpenFiles,
       _openFile = openFile ?? _systemOpenFile,
       _directory = directory ?? file_selector.getDirectoryPath,
       _saveLocation = saveLocation ?? _systemSaveLocation;

  final Future<List<String>> Function() _openFiles;
  final Future<String?> Function() _openFile;
  final Future<String?> Function() _directory;
  final Future<String?> Function(String suggestedName) _saveLocation;

  static Future<List<String>> _systemOpenFiles() async => [
    for (final file in await file_selector.openFiles()) file.path,
  ];

  static Future<String?> _systemOpenFile() async => (await file_selector.openFile())?.path;

  static Future<String?> _systemSaveLocation(String suggestedName) async =>
      (await file_selector.getSaveLocation(suggestedName: suggestedName))?.path;

  Future<List<LocalFile>> pickFiles({required bool allowMultiple}) async {
    final paths = allowMultiple ? await _openFiles() : [?await _openFile()];
    final files = <LocalFile>[];
    for (final path in paths) {
      try {
        files.add(await describeFile(path));
      } on FileSystemException {
        // Gone or unreadable since it was chosen: left out.
      }
    }
    return files;
  }

  /// Null when the user cancelled.
  Future<FolderScan?> pickFolder() async {
    final path = await _directory();
    return path == null ? null : walkFolder(path);
  }

  Future<String?> pickSaveLocation(String suggestedName) => _saveLocation(suggestedName);
}
