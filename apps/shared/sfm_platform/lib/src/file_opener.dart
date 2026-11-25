// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:open_file/open_file.dart';

class FileOpenException implements Exception {
  /// file_not_found | no_app | permission_denied | open_failed | reveal_failed
  const FileOpenException(this.code);

  final String code;

  @override
  String toString() => 'FileOpenException($code)';
}

/// Opens a file with the app the system has for it.
class FileOpener {
  FileOpener({Future<OpenResult> Function(String path)? open}) : _open = open ?? OpenFile.open;

  final Future<OpenResult> Function(String path) _open;

  Future<void> open(String path) async {
    final code = switch ((await _open(path)).type) {
      ResultType.done => null,
      ResultType.fileNotFound => 'file_not_found',
      ResultType.noAppToOpen => 'no_app',
      ResultType.permissionDenied => 'permission_denied',
      ResultType.error => 'open_failed',
    };
    if (code != null) {
      throw FileOpenException(code);
    }
  }
}
