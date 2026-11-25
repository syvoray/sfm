// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:convert';

import 'package:sfm_api/sfm_api.dart';

import '../cache/local_cache.dart';
import '../mapping.dart';
import '../value.dart';

/// A value, and whether it came from the cache because the server could not be reached.
class Fresh<T> {
  const Fresh(this.value, {this.offline = false, this.savedAt});

  final T value;
  final bool offline;
  final DateTime? savedAt; // when the cached copy was saved

  Map<String, Object?> get _fields => {'value': value, 'offline': offline, 'savedAt': savedAt};

  @override
  bool operator ==(Object other) => other is Fresh<T> && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('Fresh', _fields);
}

/// What the server answers, kept under key; on a transient failure, the copy kept before, marked
/// offline. With key null (a page after the first) nothing is kept or read: the failure stands.
Future<Fresh<T>> freshOrCached<A extends Object, T>({
  required LocalCache cache,
  required String serverId,
  required String? key,
  required Future<A> Function() fetch,
  required T Function(A answer) fromApi,
  required T Function(Map<String, Object?> json) fromJson,
}) async {
  try {
    final answer = await fetch();
    if (key != null) {
      await cache.putEntry(serverId, key, jsonEncode(apiToJson(answer)));
    }
    return Fresh(fromApi(answer));
  } on SfmApiException catch (e) {
    final cached = key == null || !e.isTransient ? null : await cache.entry(serverId, key);
    if (cached == null) {
      rethrow;
    }
    final json = jsonDecode(cached.json) as Map<String, Object?>;
    return Fresh(fromJson(json), offline: true, savedAt: cached.savedAt);
  }
}
