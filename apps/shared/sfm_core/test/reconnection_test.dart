// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// eventStreamProvider is a StreamProvider, and Riverpod 3 notifies its listeners only of a value
// that differs from the last one: each reconnection must be an event of its own.

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_api/models.dart';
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

void main() {
  late CoreHarness h;
  late ProviderContainer c;
  setUp(() async {
    h = await CoreHarness.create();
    h.server.seedAdmin();
    h.server.features = ['files', 'ai', 'ingestion', 'search', 'ask'];
    h.server.bindAllRolesLocally();
    c = h.container();
    await signedIn(c);
  });
  tearDown(() => h.dispose());

  test('every reconnection reads the AI status again, not only the first', () async {
    c.listen(aiStatusProvider, (_, _) {});
    expect((await c.read(aiStatusProvider.future))!.role(SfmAiRole.chat).bound, isTrue);
    await waitFor(() => h.server.openEventStreams == 1, 'stream open');

    // First drop: the stream comes back, reconnected refreshes the status.
    final before = h.server.count('GET', '/v1/ai/status');
    h.server.closeEventStreams();
    await waitFor(
      () => h.server.count('GET', '/v1/ai/status') == before + 1,
      'first reconnection refreshed the status',
    );
    await waitFor(() => h.server.openEventStreams == 1, 'stream back');

    // Second drop, nothing else on the stream in between. While it is down an admin unbinds chat,
    // and the ai.status event reaches no stream.
    h.server.closeEventStreams();
    await c.read(apiProvider)!.ai.unbind(ApiAiRole.chat);
    await waitFor(() => h.server.openEventStreams == 1, 'stream back again');

    // After the second reconnection the badge must not keep saying chat runs where it did.
    await waitFor(
      () => c.read(aiStatusProvider).value?.role(SfmAiRole.chat).bound == false,
      'second reconnection refreshed the status (GET /v1/ai/status seen '
      '${h.server.count('GET', '/v1/ai/status')} times)',
    );
  });
}
