// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';

import 'support.dart';

void main() {
  late CoreHarness h;
  late FakeAccount admin;
  late ProviderContainer c;
  setUp(() async {
    h = await CoreHarness.create();
    admin = h.server.seedAdmin();
    h.server.features = ['files', 'ai', 'ingestion', 'search', 'ask'];
    c = h.container();
    await signedIn(c);
    final a = h.server.seedFile(admin, admin.rootId, 'contrato-aluguel.pdf', [
      1,
    ], mime: 'application/pdf');
    h.server.setChunks(a.id, const [
      FakeChunk(kind: 'content', text: 'Cláusula 5ª — Do reajuste anual pelo IGP-M', page: 3),
    ]);
    final v = h.server.seedFile(admin, admin.rootId, 'vistoria.mp4', [
      0,
      0,
      0,
      24,
    ], mime: 'video/mp4');
    h.server.setChunks(v.id, const [
      FakeChunk(
        kind: 'transcript',
        text: 'o reajuste anual será pelo IGP-M',
        startMs: 761000,
        endMs: 790000,
      ),
    ]);
  });
  tearDown(() => h.dispose());

  AskState ask() => c.read(askControllerProvider);
  AskController controller() => c.read(askControllerProvider.notifier);

  test('search maps the result and next continues it', () async {
    final repo = c.read(searchRepositoryProvider);
    final first = await repo.search('reajuste IGP-M', limit: 1);
    expect(
      (first.hits.single.file.name, first.hits.single.matches.single.locator.page),
      ('contrato-aluguel.pdf', 3),
    );
    final second = await repo.next(first.nextCursor!);
    expect(
      (second.hits.single.file.name, second.hits.single.matches.single.locator.start),
      ('vistoria.mp4', const Duration(milliseconds: 761000)),
    );
  });

  test('explicit filters and understand reach the server', () async {
    await c
        .read(searchRepositoryProvider)
        .search(
          'reajuste',
          filters: const SfmSearchFilters(mediaKinds: [SfmMediaKind.video]),
          understand: false,
        );
    expect(h.server.searchRequests.last, {
      'query': 'reajuste',
      'filters': {
        'media_kinds': ['video'],
      },
      'understand': false,
      'limit': 20,
    });
  });

  test('suggestions by name and similar files', () async {
    final repo = c.read(searchRepositoryProvider);
    final contract = (await repo.suggest('contr')).single;
    final video = h.server.nodeAt(admin, '/vistoria.mp4')!;
    h.server.similarFiles[contract.id] = [video.id];
    expect((await repo.similar(contract.id)).single.file.name, 'vistoria.mp4');
  });

  test(
    'ask goes from searching to answering to done, and citations exist only at the end',
    () async {
      final hold = Completer<void>();
      h.server.askScript = FakeAskScript(
        deltas: ['O reajuste segue ', 'o IGP-M [1].'],
        citations: [1],
        hold: hold.future,
      );
      c.listen(askControllerProvider, (_, _) {});
      final asking = controller().ask('  como é o reajuste?  ');
      await until(() => ask().phase == AskPhase.answering);
      expect((ask().question, ask().answer), ('como é o reajuste?', ''));
      // By the fake search's score: the video holds "o" and "reajuste", the contract "reajuste".
      expect(ask().sources.map((s) => s.fileName), ['vistoria.mp4', 'contrato-aluguel.pdf']);
      expect(ask().citations, isEmpty);
      hold.complete();
      await asking;
      expect(
        (ask().phase, ask().answer, ask().outcome),
        (AskPhase.done, 'O reajuste segue o IGP-M [1].', SfmAskOutcome.answered),
      );
      expect(ask().citations, {1});
    },
  );

  test('a problem before the stream fails with its code and no sources', () async {
    h.server.askScript = FakeAskScript(problemStatus: 429, problemCode: 'ask_in_progress');
    c.listen(askControllerProvider, (_, _) {});
    await controller().ask('reajuste');
    expect((ask().phase, ask().error?.code), (AskPhase.failed, 'ask_in_progress'));
    expect(ask().sources, isEmpty);
    expect(ask().incomplete, isFalse); // no text arrived
  });

  test('a dropped connection keeps the partial answer and marks it incomplete', () async {
    h.server.askScript = FakeAskScript(deltas: ['O reajuste '], cut: true);
    c.listen(askControllerProvider, (_, _) {});
    await controller().ask('reajuste');
    expect(
      (ask().phase, ask().answer, ask().incomplete, ask().error?.code),
      (AskPhase.failed, 'O reajuste ', true, 'stream_ended'),
    );
  });

  test('cancel closes the request and keeps what arrived; the next question works', () async {
    h.server.askScript = FakeAskScript(hold: Completer<void>().future);
    c.listen(askControllerProvider, (_, _) {});
    unawaited(controller().ask('reajuste'));
    await until(() => ask().phase == AskPhase.answering);
    await controller().cancel();
    expect((ask().phase, ask().sources.length), (AskPhase.canceled, 2)); // both files say reajuste
    await until(() => h.server.openAskStreams == 0);
    expect(ask().phase, AskPhase.canceled); // also once the stream ended
    await controller().ask('reajuste');
    expect(ask().phase, AskPhase.done);
  });

  test('a blank question does nothing, and a new question cancels the one running', () async {
    c.listen(askControllerProvider, (_, _) {});
    await controller().ask('   ');
    expect((ask().phase, h.server.askRequests.length), (AskPhase.idle, 0));
    h.server.askScript = FakeAskScript(hold: Completer<void>().future);
    unawaited(controller().ask('primeira'));
    await until(() => ask().phase == AskPhase.answering);
    await controller().ask('reajuste');
    expect((ask().question, ask().phase), ('reajuste', AskPhase.done));
    await until(() => h.server.openAskStreams == 0);
  });

  test('disposing the controller cancels the question', () async {
    h.server.askScript = FakeAskScript(hold: Completer<void>().future);
    final sub = c.listen(askControllerProvider, (_, _) {});
    unawaited(controller().ask('reajuste'));
    await until(() => h.server.openAskStreams == 1);
    sub.close();
    await until(() => h.server.openAskStreams == 0);
  });
}
