// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:sfm_api/sfm_api.dart';
import 'package:test/test.dart';

void main() {
  test('blocks become messages; comments are skipped', () {
    expect(
      SseDecoder().add(
        'event: sources\ndata: {"sources":[]}\n\n: keep-alive\n\n'
        'event: delta\ndata: {"text":"a"}\n\n',
      ),
      [const SseMessage('sources', '{"sources":[]}'), const SseMessage('delta', '{"text":"a"}')],
    );
  });

  test('a message split across chunks waits for its end, with CRLF or LF', () {
    final decoder = SseDecoder();
    expect(decoder.add('event: del'), isEmpty);
    expect(decoder.add('ta\ndata: {"text":'), isEmpty);
    expect(decoder.add('"b"}\r\n\r\n'), [const SseMessage('delta', '{"text":"b"}')]);
  });

  test('data lines join with a newline, a block without event is "message", '
      'a block without data is dropped', () {
    expect(SseDecoder().add('data: one\ndata: two\n\n'), [const SseMessage('message', 'one\ntwo')]);
    expect(SseDecoder().add('event: done\n\n'), isEmpty);
  });
}
