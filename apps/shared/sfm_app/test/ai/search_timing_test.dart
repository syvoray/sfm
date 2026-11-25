// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:dio/dio.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/testing.dart';

import '../support/harness.dart';

/// The fake's answers, with name suggestions a second late, as a slow network may.
class _SlowSuggestions implements HttpClientAdapter {
  _SlowSuggestions(this._inner);

  final HttpClientAdapter _inner;

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    if (options.path.endsWith('/v1/suggest')) {
      await Future<void>.delayed(const Duration(seconds: 1));
    }
    return _inner.fetch(options, requestStream, cancelFuture);
  }

  @override
  void close({bool force = false}) => _inner.close(force: force);
}

/// The fake's answers, except that the request to [path] waits for [hold] when one is set.
class _Held implements HttpClientAdapter {
  _Held(this._inner, this.path);

  final HttpClientAdapter _inner;
  final String path;
  Completer<void>? hold;

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    if (options.path.endsWith(path)) {
      await hold?.future;
    }
    return _inner.fetch(options, requestStream, cancelFuture);
  }

  @override
  void close({bool force = false}) => _inner.close(force: force);
}

void main() {
  testWidgets('suggestions asked before Enter do not open over the results after it', (
    tester,
  ) async {
    final h = await AppHarness.create(tester, features: aiFeatures);
    final contract = h.server.seedFile(h.account!, h.account!.rootId, 'contrato-aluguel.pdf', [
      1,
    ], mime: 'application/pdf');
    h.server.setChunks(contract.id, const [
      FakeChunk(kind: 'content', text: 'contrato de aluguel', page: 1),
    ]);
    h.adapter = _SlowSuggestions(h.server.adapter());
    await h.pump(tester, location: '/search?q=reajuste');
    await tester.enterText(find.byKey(const Key('search.field')), 'contrato');
    await tester.pump(const Duration(milliseconds: 300)); // asked; the answer takes a second
    await tester.testTextInput.receiveAction(TextInputAction.search); // Enter: search now
    await tester.pump();
    await tester.pump(const Duration(seconds: 1)); // the suggestions answer arrives
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/search?q=contrato');
    expect(
      find.byKey(Key('search.suggestion.${contract.id}')),
      findsNothing,
      reason: 'the suggestion list was closed on submit and must stay closed',
    );
  });

  testWidgets('a search on its way says so, until its results come', (tester) async {
    final h = await AppHarness.create(tester, features: aiFeatures);
    final held = _Held(h.server.adapter(), '/v1/search')..hold = Completer<void>();
    h.adapter = held;
    await h.pump(tester, location: '/search?q=reajuste');
    expect(find.text('Searching…'), findsOneWidget);
    held.hold!.complete();
    await tester.pumpAndSettle();
    expect(find.text('Searching…'), findsNothing);
    expect(find.text('No files match.'), findsOneWidget);
  });

  testWidgets('similar files on their way say so', (tester) async {
    final h = await AppHarness.create(tester, features: aiFeatures);
    final file = h.server.seedFile(
      h.account!,
      h.account!.rootId,
      'contrato.pdf',
      [1],
      mime: 'application/pdf',
      pipeline: const {'version_id': 'v1', 'status': 'ready', 'stages': <String, Object?>{}},
    );
    h.server.setAnalysis(file.id, {
      'version_id': 'v1',
      'title': 'Contrato',
      'summary': 'Aluguel.',
      'category': 'legal',
      'doc_type': 'contrato',
      'language': 'pt-BR',
      'entities': {
        'people': <Object?>[],
        'organizations': <Object?>[],
        'places': <Object?>[],
        'products': <Object?>[],
      },
      'key_dates': <Object?>[],
      'amounts': <Object?>[],
      'sensitivity': 'none',
      'suggested_name': '',
      'confidence': 0.9,
      'model': 'fake-chat',
      'user_fields': <Object?>[],
      'updated_at': '2026-11-22T10:06:00Z',
    });
    final held = _Held(h.server.adapter(), '/similar')..hold = Completer<void>();
    h.adapter = held;
    await h.pump(tester, location: '/file/${file.id}?tab=insights', size: const Size(1440, 900));
    expect(find.text('Looking for similar files…'), findsOneWidget);
    held.hold!.complete();
    await tester.pumpAndSettle();
    expect(find.text('Looking for similar files…'), findsNothing);
  });
}
