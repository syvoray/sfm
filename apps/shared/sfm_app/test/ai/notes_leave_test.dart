// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';

import '../support/harness.dart';

/// The fake's answers, writes held a second as a slow network may.
class _SlowWrites implements HttpClientAdapter {
  _SlowWrites(this._inner);

  final HttpClientAdapter _inner;

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    if (options.method != 'GET') {
      await Future<void>.delayed(const Duration(seconds: 1));
    }
    return _inner.fetch(options, requestStream, cancelFuture);
  }

  @override
  void close({bool force = false}) => _inner.close(force: force);
}

void main() {
  testWidgets('a note sent just before leaving the tab does not throw', (tester) async {
    final h = await AppHarness.create(tester, features: aiFeatures);
    final a = h.server.seedFile(h.account!, h.account!.rootId, 'contrato.pdf', [
      1,
    ], mime: 'application/pdf');
    h.adapter = _SlowWrites(h.server.adapter());
    await h.pump(tester, location: '/file/${a.id}?tab=notes', size: const Size(1440, 900));
    await tester.enterText(find.byKey(const Key('notes.text')), 'ver a cláusula 4');
    await tester.tap(find.byKey(const Key('notes.send')));
    await tester.pump();
    await tester.tap(find.text('Preview')); // while the note is on its way
    await tester.pumpAndSettle();
    await tester.pump(const Duration(seconds: 2));
    await tester.pumpAndSettle();
    expect(h.server.notesOf(a.id), hasLength(1));
  });
}
