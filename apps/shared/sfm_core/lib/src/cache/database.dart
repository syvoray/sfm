// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:drift/drift.dart';
import 'package:drift/native.dart';
import 'package:path/path.dart' as p;
import 'package:path_provider/path_provider.dart';

part 'database.g.dart';

/// The servers this device knows.
@DataClassName('ServerRow')
class Servers extends Table {
  TextColumn get id => text()();
  TextColumn get baseUrl => text()();
  TextColumn get name => text()();
  TextColumn get instanceId => text().nullable()();
  DateTimeColumn get lastUsedAt => dateTime()();
  BoolColumn get current => boolean().withDefault(const Constant(false))();

  @override
  Set<Column<Object>> get primaryKey => {id};
}

/// The JSON of lists and metadata already seen, per server and key.
@DataClassName('CachedEntryRow')
class CachedEntries extends Table {
  TextColumn get serverId => text()();
  TextColumn get key => text()();
  TextColumn get json => text()();
  DateTimeColumn get savedAt => dateTime()();

  @override
  Set<Column<Object>> get primaryKey => {serverId, key};
}

/// Downloaded file versions.
@DataClassName('DownloadRow')
class Downloads extends Table {
  TextColumn get serverId => text()();
  TextColumn get fileId => text()();
  TextColumn get versionId => text()();
  TextColumn get path => text()();
  IntColumn get size => integer()();
  DateTimeColumn get lastAccess => dateTime()();

  @override
  Set<Column<Object>> get primaryKey => {serverId, fileId, versionId};
}

/// Transfers to resume, as JSON documents; the rowid keeps the order they were first saved in.
@DataClassName('TransferRow')
class Transfers extends Table {
  TextColumn get id => text()();
  TextColumn get serverId => text()();
  TextColumn get json => text()();
  DateTimeColumn get updatedAt => dateTime()();

  @override
  Set<Column<Object>> get primaryKey => {id};
}

@DataClassName('SettingRow')
class Settings extends Table {
  TextColumn get key => text()();
  TextColumn get value => text()();

  @override
  Set<Column<Object>> get primaryKey => {key};
}

@DriftDatabase(tables: [Servers, CachedEntries, Downloads, Transfers, Settings])
class SfmDatabase extends _$SfmDatabase {
  SfmDatabase(super.executor);

  /// sfm.sqlite in the application documents directory, opened on a background isolate.
  factory SfmDatabase.open() => SfmDatabase(
    LazyDatabase(() async {
      final documents = await getApplicationDocumentsDirectory();
      return NativeDatabase.createInBackground(File(p.join(documents.path, 'sfm.sqlite')));
    }),
  );

  @override
  int get schemaVersion => 1;
}
