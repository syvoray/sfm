// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// One server-sent event.
class SseMessage {
  const SseMessage(this.event, this.data);

  final String event; // "message" when the block has no event line
  final String data; // data lines joined with "\n"

  @override
  bool operator ==(Object other) =>
      other is SseMessage && other.event == event && other.data == data;

  @override
  int get hashCode => Object.hash(event, data);

  @override
  String toString() => 'SseMessage($event, $data)';
}

/// Server-sent events from decoded text, chunk after chunk.
class SseDecoder {
  String _pending = '';
  String? _event;
  final List<String> _data = [];

  /// Feeds decoded text; returns the messages this chunk completed. Lines end with \n or \r\n;
  /// lines that start with ":" are comments; a block without data lines is dropped; a partial line
  /// waits for the next chunk. A field is the text up to ":", and its value loses one leading
  /// space; id and retry are ignored.
  List<SseMessage> add(String chunk) {
    _pending += chunk;
    final messages = <SseMessage>[];
    for (var end = _pending.indexOf('\n'); end >= 0; end = _pending.indexOf('\n')) {
      var line = _pending.substring(0, end);
      _pending = _pending.substring(end + 1);
      if (line.endsWith('\r')) {
        line = line.substring(0, line.length - 1);
      }
      if (line.isEmpty) {
        if (_data.isNotEmpty) {
          messages.add(SseMessage(_event ?? 'message', _data.join('\n')));
        }
        _event = null;
        _data.clear();
        continue;
      }
      if (line.startsWith(':')) {
        continue; // a comment, such as a keep-alive
      }
      final colon = line.indexOf(':');
      final field = colon < 0 ? line : line.substring(0, colon);
      var value = colon < 0 ? '' : line.substring(colon + 1);
      if (value.startsWith(' ')) {
        value = value.substring(1);
      }
      switch (field) {
        case 'event':
          _event = value;
        case 'data':
          _data.add(value);
      }
    }
    return messages;
  }
}
