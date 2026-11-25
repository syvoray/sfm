// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:convert';

import 'fake_router.dart';
import 'fake_server.dart';

/// How the next POST /v1/ask goes.
class FakeAskScript {
  FakeAskScript({
    this.sources,
    this.deltas = const [],
    this.citations = const [],
    this.outcome = 'answered',
    this.degraded = const [],
    this.errorCode,
    this.problemStatus,
    this.problemCode,
    this.hold,
    this.cut = false,
  });

  final List<Map<String, Object?>>? sources; // AskSource JSON; null: from the fake search
  final List<String> deltas;
  final List<int> citations;
  final String outcome; // answered | no_sources
  final List<Map<String, Object?>> degraded;
  final String? errorCode; // after the deltas, an error event with this code instead of done
  final int? problemStatus; // with problemCode: a problem response before the stream
  final String? problemCode;
  final Future<void>? hold; // awaited after the sources event: a test sees the stream midway
  final bool cut; // after the deltas the stream just ends, like a dropped connection
}

/// The sources the default answer is built from, at most.
const _maxSources = 12;

/// Ask (P07): a stream of server-sent events, sources, deltas, then done or error, made in
/// microtasks only (no Timer), so widget tests can read it without real time.
class FakeAsk {
  FakeAsk(this._server);

  final SfmFakeServer _server;

  /// The next POST /v1/ask; null answers from the fake search. It is used once.
  FakeAskScript? script;

  /// The bodies of POST /v1/ask.
  final List<Map<String, Object?>> requests = [];

  int _open = 0;

  /// Ask responses whose body the client still reads.
  int get openStreams => _open;

  void register(FakeRouter router) {
    router.add('POST', '/v1/ask', (r, p) => _server.authorized(r, (c) => _ask(r, c)));
  }

  FakeResponse _ask(FakeRequest r, FakeCaller c) {
    final body = r.jsonObject();
    final question = body?['question'];
    if (body == null || question is! String) {
      return FakeResponse.badRequest();
    }
    requests.add(body);
    final script = this.script;
    this.script = null;
    if (script?.problemStatus case final int status) {
      return FakeResponse.problem(status, script!.problemCode ?? 'problem');
    }
    if (question.trim().isEmpty) {
      return FakeResponse.problem(422, 'question_required');
    }
    final sources = script?.sources ?? _sources(c, question);
    final deltas =
        script?.deltas ??
        [
          if (sources.isNotEmpty) ...['From your files: ', '${sources.first['file_name']} [1].'],
        ];
    final citations = script?.citations ?? [if (sources.isNotEmpty) 1];
    final outcome = script?.outcome ?? (sources.isEmpty ? 'no_sources' : 'answered');
    final degraded = script == null || script.degraded.isEmpty
        ? _server.search.degraded
        : script.degraded;

    final controller = StreamController<List<int>>();
    var open = true;
    void release() {
      if (open) {
        open = false;
        _open--;
      }
    }

    _open++;
    controller.onCancel = release;
    List<int> event(String name, Object? data) =>
        utf8.encode('event: $name\ndata: ${jsonEncode(data)}\n\n');
    unawaited(() async {
      controller.add(event('sources', {'sources': sources}));
      final hold = script?.hold;
      if (hold != null) {
        await hold;
      }
      if (!open) {
        return;
      }
      for (final text in deltas) {
        controller.add(event('delta', {'text': text}));
      }
      if (script?.cut ?? false) {
        release();
        unawaited(controller.close());
        return;
      }
      if (script?.errorCode case final String code) {
        final status = code == 'internal' ? 500 : 503;
        controller.add(
          event('error', {
            'type': 'about:blank',
            'title': status == 500 ? 'Internal Server Error' : 'Service Unavailable',
            'status': status,
            'code': code,
          }),
        );
      } else {
        controller.add(
          event('done', {
            'outcome': outcome,
            'usage': {'input_tokens': 100, 'output_tokens': deltas.length},
            'degraded': degraded,
            'citations': citations,
          }),
        );
      }
      release();
      unawaited(controller.close());
    }());
    return FakeResponse(
      200,
      headers: {
        'content-type': 'text/event-stream',
        'cache-control': 'no-cache',
        'x-accel-buffering': 'no',
      },
      body: controller.stream,
    );
  }

  /// The best passage of each of the first files the fake search finds, numbered from 1.
  List<Map<String, Object?>> _sources(FakeCaller c, String question) => [
    for (final (i, hit) in _server.search.find(c, question, const {}).take(_maxSources).indexed)
      {
        'number': i + 1,
        'node_id': hit.node.id,
        'chunk_id': hit.matches.first.match.chunkId,
        'file_name': hit.node.name,
        'kind': hit.matches.first.match.kind,
        'text': hit.matches.first.match.text,
        'locator': hit.matches.first.match.locator,
      },
  ];
}
