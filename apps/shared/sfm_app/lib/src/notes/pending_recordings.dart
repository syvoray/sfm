// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';

/// A recording that could not be sent, and why.
class PendingRecording {
  const PendingRecording(this.path, this.error);

  final String path;
  final Object error;
}

/// The recordings that could not be sent, until they are sent again or discarded, by
/// pendingRecordingKey: they live apart from the notes tab, so that leaving it, or a failure that
/// comes after leaving, loses nothing.
class PendingRecordings extends Notifier<Map<String, PendingRecording>> {
  @override
  Map<String, PendingRecording> build() => const {};

  void keep(String key, PendingRecording recording) => state = {...state, key: recording};

  void forget(String key) => state = {...state}..remove(key);
}

/// A file's pending recording, apart for each account: one that signs in after another on this
/// device never sees, nor sends, the other's.
String pendingRecordingKey(String? userId, String fileId) => '${userId ?? ''}/$fileId';

final pendingRecordingsProvider =
    NotifierProvider<PendingRecordings, Map<String, PendingRecording>>(PendingRecordings.new);
