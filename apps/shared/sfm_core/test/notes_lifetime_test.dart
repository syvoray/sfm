// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_core/providers.dart';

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
  late FakeAccount admin;
  late ProviderContainer c;
  setUp(() async {
    h = await CoreHarness.create();
    admin = h.server.seedAdmin();
    h.server.features = ['files', 'ai', 'ingestion'];
    c = h.container();
    await signedIn(c);
  });
  tearDown(() => h.dispose());

  test('notes no screen shows any more are not read again on every reconnection', () async {
    final files = [
      for (var i = 0; i < 5; i++)
        h.server.seedFile(admin, admin.rootId, 'f$i.pdf', [1], mime: 'application/pdf'),
    ];
    // Something keeps the event stream open, as the shell does.
    c.listen(eventStreamProvider, (_, _) {});
    // The user opens the notes tab of five files, one after the other, and leaves each.
    for (final f in files) {
      final sub = c.listen(fileNotesProvider(f.id), (_, _) {});
      await c.read(fileNotesProvider(f.id).future);
      sub.close();
    }
    await waitFor(() => h.server.openEventStreams == 1, 'stream open');
    int reads() =>
        [for (final f in files) h.server.count('GET', '/v1/files/${f.id}/notes')]
            .reduce((a, b) => a + b);
    final before = reads();

    h.server.closeEventStreams();
    await waitFor(() => h.server.openEventStreams == 1, 'stream back');
    await Future<void>.delayed(const Duration(milliseconds: 200));

    expect(reads() - before, 0, reason: 'no screen shows these notes');
  });
}
