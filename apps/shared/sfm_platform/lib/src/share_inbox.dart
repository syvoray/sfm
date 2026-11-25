// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter/services.dart';

import 'buffered_broadcast.dart';
import 'models.dart';
import 'native_channel.dart';

/// Shared items from the share sheet (Android intent, iOS extension). Each native batch is
/// delivered once, even if the native side reports it twice.
class ShareInbox {
  ShareInbox(this._channel);

  final SfmNativeChannel _channel;
  final _batches = BufferedBroadcast<List<ShareItem>>();

  /// The batches delivered already: the native side marks a batch delivered when it is drained,
  /// so a repeat only comes from a failure between the two sides.
  final _delivered = <String>{};
  Future<void>? _started;

  Stream<List<ShareItem>> get batches => _batches.stream;

  /// Drains now and again whenever the native side says shares are available. Idempotent.
  Future<void> start() => _started ??= _start();

  Future<void> _start() async {
    // Listened to before the first drain, so that nothing announced meanwhile is missed.
    _channel.sharesAvailable.listen((_) => unawaited(_drainQuietly()));
    await _drain();
  }

  /// A drain that fails leaves the batches on the native side, for the next one.
  Future<void> _drainQuietly() async {
    try {
      await _drain();
    } on PlatformException {
      // Drained again on the next nudge.
    }
  }

  Future<void> _drain() async {
    for (final batch in await _channel.drainShares()) {
      if (batch['id'] case final String id when _delivered.add(id)) {
        final items = shareItemsFromBatch(batch);
        if (items.isNotEmpty) {
          _batches.add(items);
        }
      }
    }
  }
}

/// Decodes one native batch; items that do not match the protocol are skipped. modified_ms is
/// UTC, and an empty mime is none.
List<ShareItem> shareItemsFromBatch(Map<String, Object?> batch) => [
  if (batch['items'] case final List<Object?> items)
    for (final item in items) ?_itemOf(item),
];

ShareItem? _itemOf(Object? item) {
  switch (item) {
    case {
      'kind': 'file',
      'path': final String path,
      'name': final String name,
      'size': final int size,
      'modified_ms': final int modified,
    }:
      final mime = item['mime'];
      return ShareFile(
        LocalFile(
          path: path,
          name: name,
          size: size,
          modified: DateTime.fromMillisecondsSinceEpoch(modified, isUtc: true),
          mimeType: mime is String && mime.isNotEmpty ? mime : null,
        ),
      );
    case {'kind': 'text', 'text': final String text}:
      return ShareText(text);
  }
  return null;
}
