// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:convert';

import 'fake_accounts.dart';
import 'fake_router.dart';
import 'fake_server.dart';

class _OpenStream {
  _OpenStream(this.account, this.controller);
  final FakeAccount account;
  final StreamController<List<int>> controller;
}

/// The event streams of the fake server (GET /v1/events, P02 part A): one text/event-stream per
/// connection, `: connected` first, then the events of the account's spaces.
class FakeEvents {
  FakeEvents(this._server);

  final SfmFakeServer _server;
  final List<_OpenStream> _open = [];
  int _seq = 0; // of the change log, across spaces

  int get openStreams => _open.length;

  void register(FakeRouter router) {
    router.add('GET', '/v1/events', (r, p) => _server.authorized(r, _subscribe));
  }

  FakeResponse _subscribe(FakeCaller c) {
    late final _OpenStream stream;
    final controller = StreamController<List<int>>(onCancel: () => _open.remove(stream));
    stream = _OpenStream(c.account, controller);
    _open.add(stream);
    controller.add(utf8.encode(': connected\n\n'));
    return FakeResponse(
      200,
      headers: {
        'content-type': 'text/event-stream',
        'cache-control': 'no-cache',
        'x-accel-buffering': 'no',
      },
      body: controller.stream,
    );
  }

  /// An event to every open stream, or to the streams of one account.
  void emit(String type, Map<String, Object?> data, {FakeAccount? to}) =>
      _send(type, data, (a) => to == null || a == to);

  /// What every change of the files service becomes (changes.Append): node.changed with the
  /// next seq, for the streams of the accounts of the space.
  void nodeChanged(String spaceId, String nodeId, String op) => _send('node.changed', {
    'space_id': spaceId,
    'node_id': nodeId,
    'op': op,
    'seq': ++_seq,
  }, (a) => a.spaceId == spaceId);

  /// An event to the streams of the accounts of a space.
  void toSpace(String spaceId, String type, Map<String, Object?> data) =>
      _send(type, data, (a) => a.spaceId == spaceId);

  /// A `: ping` comment on every open stream.
  void ping() {
    for (final s in List.of(_open)) {
      s.controller.add(utf8.encode(': ping\n\n'));
    }
  }

  /// Ends the open streams, as a proxy or a server restart would.
  void closeAll() {
    for (final s in List.of(_open)) {
      _open.remove(s);
      unawaited(s.controller.close());
    }
  }

  void _send(String type, Map<String, Object?> data, bool Function(FakeAccount) to) {
    final frame = utf8.encode('event: $type\ndata: ${jsonEncode(data)}\n\n');
    for (final s in List.of(_open)) {
      if (to(s.account)) {
        s.controller.add(frame);
      }
    }
  }
}
