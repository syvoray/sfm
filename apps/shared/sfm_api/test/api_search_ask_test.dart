// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:dio/dio.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/testing.dart';
import 'package:test/test.dart';

import 'support.dart';

void main() {
  late SfmFakeServer server;
  late FakeAccount admin;
  late SfmApi api;
  setUp(() async {
    server = SfmFakeServer();
    admin = server.seedAdmin();
    api = apiFor(server, MemoryTokenStore());
    await signIn(api);
  });
  tearDown(() async {
    api.close();
    await server.close();
  });

  FakeNode contract() {
    final a = server.seedFile(admin, admin.rootId, 'contrato-aluguel.pdf', [
      1,
    ], mime: 'application/pdf');
    server.setChunks(a.id, const [
      FakeChunk(kind: 'content', text: 'Cláusula 5ª — Do reajuste anual pelo IGP-M', page: 3),
    ]);
    return a;
  }

  FakeNode video() {
    final v = server.seedFile(admin, admin.rootId, 'vistoria.mp4', [
      0,
      0,
      0,
      24,
    ], mime: 'video/mp4');
    server.setChunks(v.id, const [
      FakeChunk(
        kind: 'transcript',
        text: 'o reajuste anual será pelo IGP-M',
        startMs: 761000,
        endMs: 790000,
      ),
    ]);
    return v;
  }

  Future<List<AskEvent>> askAll(String question) async =>
      (await api.ask.ask(ApiAskRequest(question: question))).toList();

  test('search returns files with their matches, degraded notices and pages', () async {
    final a = contract();
    final v = video();
    server.seedFile(admin, admin.rootId, 'outro.txt', [1]);
    server.searchDegraded = [
      {'code': 'dense_incomplete', 'coverage': 0.62},
    ];
    final first = await api.search.search(ApiSearchRequest(query: 'reajuste IGP-M', limit: 1));
    expect((first.hits.single.file.id, first.hits.single.matches.single.locator.page), (a.id, 3));
    expect(
      (first.degraded.single.code.toString(), first.degraded.single.coverage),
      ('dense_incomplete', 0.62),
    );
    final second = await api.search.search(
      ApiSearchRequest(query: 'reajuste IGP-M', limit: 1, cursor: first.nextCursor),
    );
    expect(
      (
        second.hits.single.file.id,
        second.hits.single.matches.single.locator.startMs,
        second.nextCursor,
      ),
      (v.id, 761000, null),
    );
  });

  test('inferred filters apply until understand is false', () async {
    contract();
    video();
    server.inferredFilters = {
      'media_kinds': ['video'],
    };
    final inferred = await api.search.search(ApiSearchRequest(query: 'reajuste'));
    expect(inferred.hits.map((h) => h.file.name), ['vistoria.mp4']);
    expect(inferred.inferredFilters.mediaKinds!.map((k) => k.toString()), ['video']);
    final plain = await api.search.search(ApiSearchRequest(query: 'reajuste', understand: false));
    expect(plain.hits.map((h) => h.file.name), ['contrato-aluguel.pdf', 'vistoria.mp4']);
    expect(plain.inferredFilters.mediaKinds, isNull);
    expect(server.searchRequests.last['understand'], false);
  });

  test('notes are searchable and point at the note', () async {
    final a = server.seedFile(admin, admin.rootId, 'reuniao.m4a', [1], mime: 'audio/mp4');
    final note = await api.notes.addText(a.id, 'lembrar de renegociar o reajuste em março');
    final match = (await api.search.search(ApiSearchRequest(query: 'renegociar')))
        .hits
        .single
        .matches
        .single;
    expect((match.kind.toString(), match.locator.noteId), ('note', note.id));
  });

  test('suggestions by name and similar files', () async {
    final a = contract();
    final v = video();
    expect((await api.search.suggest('contr')).map((f) => f.id), [a.id]);
    server.similarFiles[a.id] = [v.id];
    final similar = await api.search.similar(a.id);
    expect((similar.hits.single.file.id, similar.hits.single.score), (v.id, 0.9));
    await expectLater(
      api.search.similar('018f3b5e-7c1a-7000-8000-00000000ffff'),
      throwsA(apiError(SfmErrorKind.notFound, 'file_not_found')),
    );
  });

  test('index status, a reindex refused while one runs, and the queue', () async {
    expect((await api.search.indexStatus()).state.toString(), 'ready');
    expect(
      (await api.search.reindex(quantization: ApiReindexRequestQuantizationEnum.binary)).state
          .toString(),
      'reindexing',
    );
    expect(server.requests.lastWhere((r) => r.uri.path == '/v1/admin/index/reindex').json(), {
      'quantization': 'binary',
    });
    await expectLater(
      api.search.reindex(),
      throwsA(apiError(SfmErrorKind.conflict, 'reindex_running')),
    );
    server.queueStats = {
      'kinds': [
        {
          'kind': 'analyze',
          'queued': 2,
          'running': 1,
          'parked': 3,
          'failed': 0,
          'done': 7,
          'oldest_queued_seconds': 12.5,
        },
      ],
      'parked': [
        {'reason': 'model:vision', 'jobs': 3},
      ],
      'oldest_queued_seconds': 12.5,
    };
    final queue = await api.admin.queueStats();
    expect((queue.kinds.single.parked, queue.parked.single.reason), (3, 'model:vision'));
  });

  test('ask streams sources, then deltas, then done', () async {
    final a = contract();
    final events = await askAll('como é o reajuste?');
    expect(events.map((e) => e.runtimeType), [AskSources, AskDelta, AskDelta, AskDone]);
    final source = (events.first as AskSources).sources.single;
    expect(
      (source.number, source.nodeId, source.locator.page, source.fileName),
      (1, a.id, 3, 'contrato-aluguel.pdf'),
    );
    expect(
      events.whereType<AskDelta>().map((d) => d.text).join(),
      'From your files: contrato-aluguel.pdf [1].',
    );
    expect((events.last as AskDone).done.citations, [1]);
    final post = server.requests.lastWhere((r) => r.uri.path == '/v1/ask');
    expect(post.header('accept'), 'text/event-stream');
    expect(post.header('authorization'), startsWith('Bearer '));
    expect(post.json(), {'question': 'como é o reajuste?'});
  });

  test('a problem before the stream throws with its code', () async {
    server.askScript = FakeAskScript(problemStatus: 429, problemCode: 'ask_in_progress');
    await expectLater(
      api.ask.ask(ApiAskRequest(question: 'x')),
      throwsA(apiError(SfmErrorKind.rateLimited, 'ask_in_progress')),
    );
    server.askScript = FakeAskScript(problemStatus: 503, problemCode: 'chat_not_configured');
    await expectLater(
      api.ask.ask(ApiAskRequest(question: 'x')),
      throwsA(apiError(SfmErrorKind.unavailable, 'chat_not_configured')),
    );
  });

  test('an error event after some text arrives as AskError', () async {
    contract();
    server.askScript = FakeAskScript(deltas: ['O reajuste '], errorCode: 'chat_failed');
    final events = await askAll('reajuste');
    expect(events.map((e) => e.runtimeType), [AskSources, AskDelta, AskError]);
    expect(
      ((events.last as AskError).problem.code, (events.last as AskError).problem.kind),
      ('chat_failed', SfmErrorKind.unavailable),
    );
  });

  test('a stream that ends before done fails with stream_ended', () async {
    contract();
    server.askScript = FakeAskScript(deltas: ['O reajuste '], cut: true);
    final stream = await api.ask.ask(ApiAskRequest(question: 'reajuste'));
    final seen = <AskEvent>[];
    await expectLater(
      stream.forEach(seen.add),
      throwsA(apiError(SfmErrorKind.protocol, 'stream_ended')),
    );
    expect(seen.map((e) => e.runtimeType), [AskSources, AskDelta]);
  });

  test('cancelling the token ends the stream as cancelled', () async {
    contract();
    server.askScript = FakeAskScript(hold: Completer<void>().future);
    final cancel = CancelToken();
    final stream = await api.ask.ask(ApiAskRequest(question: 'reajuste'), cancel: cancel);
    final seen = <AskEvent>[];
    final done = stream.forEach(seen.add);
    await until(() => seen.isNotEmpty);
    cancel.cancel();
    await expectLater(done, throwsA(apiError(SfmErrorKind.cancelled)));
    expect(seen.single, isA<AskSources>());
    await until(() => server.openAskStreams == 0);
  });

  test('leaving the stream midway closes the connection', () async {
    contract();
    server.askScript = FakeAskScript(hold: Completer<void>().future);
    final stream = await api.ask.ask(ApiAskRequest(question: 'reajuste'));
    final seen = <AskEvent>[];
    final sub = stream.listen(seen.add, onError: (Object _) {});
    await until(() => seen.isNotEmpty);
    expect(server.openAskStreams, 1);
    await sub.cancel(); // the screen went away
    await until(() => server.openAskStreams == 0);
  });

  test('silence longer than the idle timeout ends the stream as a timeout', () async {
    contract();
    server.askScript = FakeAskScript(hold: Completer<void>().future);
    final stream = await api.ask.ask(
      ApiAskRequest(question: 'reajuste'),
      idleTimeout: const Duration(milliseconds: 50),
    );
    await expectLater(stream.drain<void>(), throwsA(apiError(SfmErrorKind.timeout)));
    await until(() => server.openAskStreams == 0); // and the connection is closed
  });
}
