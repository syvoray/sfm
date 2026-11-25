// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

/// The uploads between two engine tasks: while the app asks the server for its offset, or waits
/// before the next attempt, no engine task carries them, and a process that dies there must find
/// them again at the next start. Entries are an attempt's metaData, by job id.
abstract interface class TransferJournal {
  Future<Map<String, String>> read();

  Future<void> write(String id, String entry);

  Future<void> remove(String id);
}

/// In memory: for tests, where one instance shared by two ResumableTransfers stands for the disk.
class MemoryTransferJournal implements TransferJournal {
  final entries = <String, String>{};

  @override
  Future<Map<String, String>> read() async => Map.of(entries);

  @override
  Future<void> write(String id, String entry) async => entries[id] = entry;

  @override
  Future<void> remove(String id) async => entries.remove(id);
}

/// One JSON object in a file, written whole through a temporary file and a rename, so that a
/// process killed mid-write leaves the old journal. Changes run one after another. The file holds
/// upload URLs, which are credentials: it lives in the app's own support directory.
class FileTransferJournal implements TransferJournal {
  FileTransferJournal(this._file);

  /// `<application support>/sfm-transfer-journal.json`. The directory is asked for on first use,
  /// once the binding exists.
  factory FileTransferJournal.appSupport() => FileTransferJournal(
    () async =>
        File(p.join((await getApplicationSupportDirectory()).path, 'sfm-transfer-journal.json')),
  );

  final Future<File> Function() _file;
  Future<void> _last = Future.value();

  @override
  Future<Map<String, String>> read() => _serial(() async => _load(await _file()));

  @override
  Future<void> write(String id, String entry) => _serial(() async {
    final file = await _file();
    await _store(file, (await _load(file))..[id] = entry);
  });

  @override
  Future<void> remove(String id) => _serial(() async {
    final file = await _file();
    final all = await _load(file);
    if (all.remove(id) != null) {
      await _store(file, all);
    }
  });

  Future<T> _serial<T>(Future<T> Function() change) {
    final result = _last.then((_) => change());
    _last = result.then((_) {}, onError: (Object _) {});
    return result;
  }

  /// A missing or damaged journal reads as empty.
  static Future<Map<String, String>> _load(File file) async {
    final String text;
    try {
      text = await file.readAsString();
    } on FileSystemException {
      return {};
    }
    try {
      return switch (jsonDecode(text)) {
        final Map<String, Object?> all => {
          for (final MapEntry(:key, :value) in all.entries)
            if (value is String) key: value,
        },
        _ => {},
      };
    } on FormatException {
      return {};
    }
  }

  static Future<void> _store(File file, Map<String, String> all) async {
    await file.parent.create(recursive: true);
    final temporary = File('${file.path}.tmp');
    await temporary.writeAsString(jsonEncode(all), flush: true);
    await temporary.rename(file.path);
  }
}
