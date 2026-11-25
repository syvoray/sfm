// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:convert';
import 'dart:math';

import 'package:dio/dio.dart';

import 'api.dart';
import 'errors.dart';

/// One event of GET /v1/events (contract §4.7), or the stream's own reconnected.
class SfmServerEvent {
  const SfmServerEvent(this.type, this.data);

  /// Emitted after the stream came back from a drop: whatever is on screen may be stale. Its data
  /// counts the stream's reconnections ({"reconnection": n}), so that two in a row are two
  /// different events for listeners that skip a value equal to the last one.
  static const String reconnected = 'sfm.reconnected';

  final String type; // node.changed, pipeline.progress, ... (contract §4.7)
  final Map<String, Object?> data;

  @override
  bool operator ==(Object other) =>
      other is SfmServerEvent && other.type == type && _jsonEquals(other.data, data);

  @override
  int get hashCode => Object.hash(type, _jsonHash(data));

  @override
  String toString() => 'SfmServerEvent($type, $data)';
}

/// Reads server-sent events from text that arrives in pieces: a line, and so an event, may be
/// split anywhere. Lines end with LF or CRLF. A comment (a line that starts with a colon, so a
/// field without a name) and the id and retry fields are skipped; an event without data, or
/// whose data is not a JSON object, is dropped.
class SseParser {
  String _partial = '';
  String? _type;
  final List<String> _data = [];

  /// The events chunk completes.
  List<SfmServerEvent> parse(String chunk) {
    final lines = '$_partial$chunk'.split('\n');
    _partial = lines.removeLast(); // what follows the last line feed: not a line yet
    final events = <SfmServerEvent>[];
    for (final raw in lines) {
      final line = raw.endsWith('\r') ? raw.substring(0, raw.length - 1) : raw;
      if (line.isEmpty) {
        final event = _dispatch();
        if (event != null) {
          events.add(event);
        }
        continue;
      }
      final colon = line.indexOf(':');
      final field = colon < 0 ? line : line.substring(0, colon);
      var value = colon < 0 ? '' : line.substring(colon + 1);
      if (value.startsWith(' ')) {
        value = value.substring(1);
      }
      switch (field) {
        case 'event':
          _type = value;
        case 'data':
          _data.add(value);
      }
    }
    return events;
  }

  SfmServerEvent? _dispatch() {
    final type = _type ?? 'message';
    final data = _data.join('\n');
    _type = null;
    _data.clear();
    try {
      final json = jsonDecode(data);
      return json is Map<String, Object?> ? SfmServerEvent(type, json) : null;
    } on FormatException {
      return null;
    }
  }
}

/// GET /v1/events, kept open: after an end, a network error or idleTimeout without a byte it
/// waits backoff[min(attempt, last)] and reconnects, then emits SfmServerEvent.reconnected. An
/// unauthenticated answer (the session ended) stops it for good.
class EventStream {
  EventStream(this._api, {required List<Duration> backoff, required this._idleTimeout})
    : _backoff = List.unmodifiable(backoff) {
    if (_backoff.isEmpty) {
      throw ArgumentError.value(backoff, 'backoff', 'needs at least one wait');
    }
  }

  final SfmApi _api;
  final List<Duration> _backoff;
  final Duration _idleTimeout;
  final StreamController<SfmServerEvent> _events = StreamController.broadcast();
  bool _started = false;
  bool _stopped = false;
  bool _connected = false;
  CancelToken? _cancel;
  Completer<void>? _interrupt; // ends the connection or the wait in progress
  Future<void>? _loop;

  /// The events, as a broadcast stream; it closes with stop().
  Stream<SfmServerEvent> get events => _events.stream;

  bool get connected => _connected;

  void start() {
    if (_started || _stopped) {
      return;
    }
    _started = true;
    _loop = _run();
  }

  /// Closes the connection; no reconnection afterwards.
  Future<void> stop() async {
    _stopped = true;
    _cancel?.cancel();
    _wake();
    await _loop;
    _connected = false;
    await _events.close();
  }

  Future<void> _run() async {
    var attempt = 0;
    var dropped = false;
    var reconnections = 0;
    while (!_stopped) {
      try {
        await _listen(
          onOpen: () {
            if (dropped) {
              _events.add(
                SfmServerEvent(SfmServerEvent.reconnected, {'reconnection': ++reconnections}),
              );
            }
            attempt = 0;
          },
        );
      } on SfmApiException catch (e) {
        if (e.kind == SfmErrorKind.unauthenticated) {
          break; // the session ended; the refresher reported it
        }
      }
      _connected = false;
      if (_stopped) {
        break;
      }
      dropped = true;
      await _wait(_backoff[min(attempt, _backoff.length - 1)]);
      attempt++;
    }
    _connected = false;
  }

  /// One connection, until it ends, fails, idles or stop() interrupts it.
  Future<void> _listen({required void Function() onOpen}) async {
    final cancel = _cancel = CancelToken();
    final Response<ResponseBody> response;
    try {
      response = await _api.authed.get<ResponseBody>(
        '/v1/events',
        cancelToken: cancel,
        options: Options(
          responseType: ResponseType.stream,
          headers: {'accept': 'text/event-stream'},
          receiveTimeout: Duration.zero, // none: idleTimeout watches the stream
        ),
      );
    } on DioException catch (e) {
      throw SfmApiException.from(e);
    }
    if (_stopped) {
      await response.data!.stream.listen(null).cancel();
      return;
    }
    _connected = true;
    onOpen();
    final ended = _interrupt = Completer<void>();
    final parser = SseParser();
    final subscription = utf8.decoder
        .bind(response.data!.stream)
        .timeout(_idleTimeout)
        .listen(
          (text) {
            for (final event in parser.parse(text)) {
              if (!_stopped) {
                _events.add(event);
              }
            }
          },
          onError: (Object _) => _wake(), // an idle timeout or a network error: reconnect
          onDone: _wake,
          cancelOnError: true,
        );
    await ended.future;
    await subscription.cancel();
  }

  /// Waits d, or less when stop() comes first.
  Future<void> _wait(Duration d) async {
    final waited = _interrupt = Completer<void>();
    final timer = Timer(d, _wake);
    await waited.future;
    timer.cancel();
  }

  void _wake() {
    final interrupt = _interrupt;
    if (interrupt != null && !interrupt.isCompleted) {
      interrupt.complete();
    }
  }
}

bool _jsonEquals(Object? a, Object? b) {
  if (a is Map && b is Map) {
    return a.length == b.length &&
        a.entries.every((e) => b.containsKey(e.key) && _jsonEquals(e.value, b[e.key]));
  }
  if (a is List && b is List) {
    if (a.length != b.length) {
      return false;
    }
    for (var i = 0; i < a.length; i++) {
      if (!_jsonEquals(a[i], b[i])) {
        return false;
      }
    }
    return true;
  }
  return a == b;
}

int _jsonHash(Object? value) => switch (value) {
  Map() => Object.hashAllUnordered(
    value.entries.map((e) => Object.hash(e.key, _jsonHash(e.value))),
  ),
  List() => Object.hashAll(value.map(_jsonHash)),
  _ => value.hashCode,
};
