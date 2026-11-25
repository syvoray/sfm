// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:io';

import 'buffered_broadcast.dart';
import 'folder_walker.dart';
import 'models.dart';
import 'native_channel.dart';

/// Files and folders dropped on the window (desktop). Folders arrive walked.
class DropInbox {
  DropInbox(this._channel, {this._walk = walkFolder, this._describe = describeFile});

  final SfmNativeChannel _channel;
  final Future<FolderScan> Function(String path) _walk;
  final Future<LocalFile> Function(String path) _describe;
  final _batches = BufferedBroadcast<List<ShareItem>>();
  StreamSubscription<List<String>>? _drops;

  Stream<List<ShareItem>> get batches => _batches.stream;

  /// Starts listening to drops. Idempotent.
  void start() {
    _drops ??= _channel.drops.listen((paths) => unawaited(_receive(paths)));
  }

  Future<void> _receive(List<String> paths) async {
    final items = <ShareItem>[];
    for (final path in paths) {
      try {
        switch (FileSystemEntity.typeSync(path, followLinks: false)) {
          case FileSystemEntityType.directory:
            items.add(ShareFolder(await _walk(path)));
          case FileSystemEntityType.file:
            items.add(ShareFile(await _describe(path)));
          default:
          // Gone since the drop, a link or something else: left out.
        }
      } on FileSystemException {
        // Gone or unreadable while it was read: left out.
      }
    }
    if (items.isNotEmpty) {
      _batches.add(items);
    }
  }
}
