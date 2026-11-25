// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:dbus/dbus.dart';
import 'package:path/path.dart' as p;

import 'file_opener.dart';
import 'native_channel.dart';

/// Shows a file in the system's file manager.
abstract interface class FileRevealer {
  Future<void> reveal(String path);
}

void _mustExist(String path) {
  if (!File(path).existsSync()) {
    throw const FileOpenException('file_not_found');
  }
}

/// macOS and Windows: the native side selects the file in Finder or Explorer.
class ChannelRevealer implements FileRevealer {
  ChannelRevealer(this._channel);

  final SfmNativeChannel _channel;

  @override
  Future<void> reveal(String path) async {
    _mustExist(path);
    if (!await _channel.reveal(path)) {
      throw const FileOpenException('reveal_failed');
    }
  }
}

/// Linux: org.freedesktop.FileManager1.ShowItems over D-Bus, else xdg-open on the folder.
class LinuxRevealer implements FileRevealer {
  LinuxRevealer({
    Future<void> Function(String fileUri)? showItem,
    Future<ProcessResult> Function(String executable, List<String> arguments)? run,
  }) : _showItem = showItem ?? _showInFileManager,
       _run = run ?? Process.run;

  final Future<void> Function(String fileUri) _showItem;
  final Future<ProcessResult> Function(String executable, List<String> arguments) _run;

  @override
  Future<void> reveal(String path) async {
    _mustExist(path);
    try {
      await _showItem(Uri.file(path).toString());
      return;
    } on Object {
      // No file manager answers on the session bus: the folder opens instead.
    }
    final result = await _run('xdg-open', [p.dirname(path)]);
    if (result.exitCode != 0) {
      throw const FileOpenException('reveal_failed');
    }
  }

  static Future<void> _showInFileManager(String fileUri) async {
    final client = DBusClient.session();
    try {
      await client.callMethod(
        destination: 'org.freedesktop.FileManager1',
        path: DBusObjectPath('/org/freedesktop/FileManager1'),
        interface: 'org.freedesktop.FileManager1',
        name: 'ShowItems',
        values: [
          DBusArray.string([fileUri]),
          const DBusString(''),
        ],
      );
    } finally {
      await client.close();
    }
  }
}
