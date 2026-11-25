// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';

import 'support.dart';

/// Polls until condition holds, failing after [within].
Future<void> waitFor(
  bool Function() condition,
  String what, {
  Duration within = const Duration(seconds: 4),
}) async {
  final end = DateTime.now().add(within);
  while (!condition()) {
    if (DateTime.now().isAfter(end)) {
      fail('$what: not within $within');
    }
    await Future<void>.delayed(const Duration(milliseconds: 10));
  }
}

/// The fake server's adapter, except that the answers of GET /v1/ai/status wait for [gate]
/// (computed when asked, delivered later: a slow network).
class _SlowStatus implements HttpClientAdapter {
  _SlowStatus(this._inner);

  final HttpClientAdapter _inner;
  Completer<void>? gate;

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    final response = await _inner.fetch(options, requestStream, cancelFuture);
    if (options.path.endsWith('/v1/ai/status') && gate != null) {
      await gate!.future;
    }
    return response;
  }

  @override
  void close({bool force = false}) => _inner.close(force: force);
}

void main() {
  late CoreHarness h;
  setUp(() async {
    h = await CoreHarness.create();
    h.server.seedAdmin();
    h.server.features = ['files', 'ai', 'ingestion', 'search', 'ask'];
    h.server.bindAllRolesLocally();
  });
  tearDown(() => h.dispose());

  // refresh() runs unawaited from the event listener: its failure must stay inside.
  test('a refresh that fails after a reconnection is not thrown into the zone', () async {
    final c = h.container();
    await signedIn(c);
    // The first read fails while the AI layer starts: no copy is kept yet.
    h.server.failNext('GET', '/v1/ai/status', FakeResponse.problem(503, 'ai_unavailable'));
    // The screens show the error state; this listener takes it too, so that only an error
    // thrown outside the provider can reach the zone.
    c.listen(aiStatusProvider, (_, _) {}, onError: (_, _) {});
    await expectLater(c.read(aiStatusProvider.future), throwsA(isA<SfmApiException>()));
    await waitFor(() => h.server.openEventStreams == 1, 'stream open');
    // The stream drops and comes back while the AI layer is still starting.
    h.server.failNext('GET', '/v1/ai/status', FakeResponse.problem(503, 'ai_unavailable'));
    final before = h.server.count('GET', '/v1/ai/status');
    h.server.closeEventStreams();
    await waitFor(() => h.server.count('GET', '/v1/ai/status') > before, 'refresh asked');
    await Future<void>.delayed(const Duration(milliseconds: 100));
    // No uncaught SfmApiException reached the zone, and the error is still what is shown.
    expect(c.read(aiStatusProvider).hasError, isTrue);
  });

  // An ai.status event that arrives while a read of GET /v1/ai/status is on its way is replaced
  // by that older read when it lands.
  test('an ai.status event is not overwritten by an older read still in flight', () async {
    final slow = _SlowStatus(h.server.adapter());
    h.adapter = slow;
    final c = h.container();
    await signedIn(c);
    c.listen(aiStatusProvider, (_, _) {});
    await c.read(aiStatusProvider.future);
    await waitFor(() => h.server.openEventStreams == 1, 'stream open');

    // The stream drops; on reconnected the controller reads the status again, and that answer,
    // computed with chat still bound, is slow to arrive.
    slow.gate = Completer<void>();
    final before = h.server.count('GET', '/v1/ai/status');
    h.server.closeEventStreams();
    await waitFor(() => h.server.count('GET', '/v1/ai/status') > before, 'refresh asked');

    // Meanwhile an admin unbinds chat; the ai.status event arrives first.
    await c.read(apiProvider)!.ai.unbind(ApiAiRole.chat);
    await waitFor(
      () => c.read(aiStatusProvider).value?.role(SfmAiRole.chat).bound == false,
      'the event applied',
    );

    // Then the older answer lands.
    slow.gate!.complete();
    await Future<void>.delayed(const Duration(milliseconds: 100));
    expect(
      c.read(aiStatusProvider).value!.role(SfmAiRole.chat).bound,
      isFalse,
      reason: 'the server unbound chat after that read was answered',
    );
  });

  test('an ai.status event that comes during the first read wins over that read', () async {
    final slow = _SlowStatus(h.server.adapter())..gate = Completer<void>();
    h.adapter = slow;
    final c = h.container();
    await signedIn(c);
    c.listen(aiStatusProvider, (_, _) {});
    await waitFor(() => h.server.openEventStreams == 1, 'stream open');
    await waitFor(() => h.server.count('GET', '/v1/ai/status') == 1, 'first read asked');
    // The first read was answered with chat bound; before it lands an admin unbinds chat.
    await c.read(apiProvider)!.ai.unbind(ApiAiRole.chat);
    await waitFor(
      () => c.read(aiStatusProvider).value?.role(SfmAiRole.chat).bound == false,
      'the event applied',
    );
    // Then the first read lands.
    slow.gate!.complete();
    await Future<void>.delayed(const Duration(milliseconds: 100));
    expect(c.read(aiStatusProvider).value!.role(SfmAiRole.chat).bound, isFalse);
  });

  test('an ai.status event this app cannot read changes nothing', () async {
    final c = h.container();
    await signedIn(c);
    c.listen(aiStatusProvider, (_, _) {});
    final before = await c.read(aiStatusProvider.future);
    await waitFor(() => h.server.openEventStreams == 1, 'stream open');
    h.server.emit('ai.status', {'roles': 'not a list'});
    await Future<void>.delayed(const Duration(milliseconds: 100));
    expect(c.read(aiStatusProvider).value, before);
  });
}
