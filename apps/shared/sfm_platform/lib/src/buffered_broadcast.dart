// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

/// A broadcast stream that keeps what is added while nobody listens and hands it, in order,
/// to the first listener.
class BufferedBroadcast<T> {
  BufferedBroadcast() {
    _controller = StreamController<T>.broadcast(onListen: _flush);
  }

  late final StreamController<T> _controller;
  final _waiting = <T>[];

  void add(T value) {
    if (_controller.hasListener) {
      _controller.add(value);
    } else {
      _waiting.add(value);
    }
  }

  void _flush() {
    final waiting = [..._waiting];
    _waiting.clear();
    waiting.forEach(_controller.add);
  }

  Stream<T> get stream => _controller.stream;

  Future<void> close() => _controller.close();
}
