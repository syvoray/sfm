// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:convert';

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

  test('delivers events and ignores comments', () async {
    final stream = api.events()..start();
    addTearDown(stream.stop);
    await until(() => server.openEventStreams == 1);
    final next = stream.events.first;
    server.ping();
    server.emit('node.changed', {
      'space_id': admin.spaceId,
      'node_id': 'n1',
      'op': 'node_created',
      'seq': 7,
    });
    expect(
      await next,
      SfmServerEvent('node.changed', {
        'space_id': admin.spaceId,
        'node_id': 'n1',
        'op': 'node_created',
        'seq': 7,
      }),
    );
    expect(stream.connected, isTrue);
  });

  test('reconnects after a drop and announces it', () async {
    final stream = api.events(backoff: const [Duration(milliseconds: 10)])..start();
    addTearDown(stream.stop);
    await until(() => server.openEventStreams == 1);
    final next = stream.events.first;
    server.closeEventStreams();
    expect((await next).type, SfmServerEvent.reconnected);
    expect(server.count('GET', '/v1/events'), 2);
  });

  test('two reconnections in a row are two different events', () async {
    // Listeners that skip a value equal to the last one (Riverpod 3 does) must see the second.
    final stream = api.events(backoff: const [Duration(milliseconds: 10)])..start();
    addTearDown(stream.stop);
    await until(() => server.openEventStreams == 1);
    var next = stream.events.first;
    server.closeEventStreams();
    final first = await next;
    await until(() => server.openEventStreams == 1);
    next = stream.events.first;
    server.closeEventStreams();
    final second = await next;
    expect((first.type, second.type), (SfmServerEvent.reconnected, SfmServerEvent.reconnected));
    expect(second, isNot(first));
  });

  test('a silent stream is replaced after the idle timeout', () async {
    final stream = api.events(
      backoff: const [Duration.zero],
      idleTimeout: const Duration(milliseconds: 50),
    )..start();
    addTearDown(stream.stop);
    expect((await stream.events.first).type, SfmServerEvent.reconnected);
  });

  test('stop closes the connection and never reconnects', () async {
    final stream = api.events(backoff: const [Duration(milliseconds: 10)])..start();
    await until(() => server.openEventStreams == 1);
    await stream.stop();
    await Future<void>.delayed(const Duration(milliseconds: 50));
    expect(server.openEventStreams, 0);
    expect(server.count('GET', '/v1/events'), 1);
    expect(stream.connected, isFalse);
    expect(await stream.events.toList().timeout(const Duration(seconds: 1)), isEmpty); // closed
  });

  test('a revoked session stops the stream and ends the session', () async {
    final ended = <SessionEndReason>[];
    api.sessionEnded.listen(ended.add);
    final stream = api.events(backoff: const [Duration(milliseconds: 10)])..start();
    addTearDown(stream.stop);
    await until(() => server.openEventStreams == 1);
    server.revokeSessionsOf(admin);
    server.closeEventStreams();
    await until(() => ended.isNotEmpty);
    expect(ended, [SessionEndReason.sessionEnded]);
    await signIn(api); // new tokens: the stopped stream stays stopped
    await Future<void>.delayed(const Duration(milliseconds: 50));
    expect(stream.connected, isFalse);
    expect(server.count('GET', '/v1/events'), 2);
  });

  test('the parser joins data lines and survives any split', () {
    const text =
        ': connected\n\nevent: a\ndata: {"x":\ndata: 1}\n\nid: 9\nretry: 5\r\n'
        'event: b\r\ndata:{"y":"ç"}\r\n\r\ndata: [1]\n\ndata: {"z":2}\n\n';
    const expected = [
      SfmServerEvent('a', {'x': 1}),
      SfmServerEvent('b', {'y': 'ç'}),
      SfmServerEvent('message', {'z': 2}), // no event field; the array was not an object
    ];
    for (var cut = 0; cut <= text.length; cut++) {
      final parser = SseParser();
      final events = [
        ...parser.parse(text.substring(0, cut)),
        ...parser.parse(text.substring(cut)),
      ];
      expect(events, expected, reason: 'split at $cut');
    }
    expect(SseParser().parse('event: a\ndata: {}\n'), isEmpty); // no blank line yet
    expect(SseParser().parse('event: a\n\n'), isEmpty); // no data: nothing to dispatch
    expect(SseParser().parse('data: {"x":1\ndata: 2}\n\n'), isEmpty); // {"x":1<LF>2} is no JSON
    expect(const SfmServerEvent('a', {'x': 1}), isNot(const SfmServerEvent('a', {'x': 1, 'y': 2})));
    expect(
      const SfmServerEvent('a', {
        'l': [
          1,
          {'m': 2},
        ],
      }).hashCode,
      const SfmServerEvent('a', {
        'l': [
          1,
          {'m': 2},
        ],
      }).hashCode,
    );
    expect(
      const SfmServerEvent('a', {
        'l': [1, 2],
      }),
      isNot(
        const SfmServerEvent('a', {
          'l': [2, 1],
        }),
      ),
    );
  });

  test('waits longer after each failure and starts over after a success', () async {
    for (var i = 0; i < 3; i++) {
      server.failNext('GET', '/v1/events', FakeResponse.problem(503, 'unavailable'));
    }
    final stream = api.events(backoff: const [Duration.zero, Duration(milliseconds: 300)])..start();
    addTearDown(stream.stop);
    await Future<void>.delayed(const Duration(milliseconds: 150));
    expect(server.count('GET', '/v1/events'), 2); // at once, then after 300 ms
    // connected turns true as this success emits its reconnected: listen only after it.
    await until(() => server.openEventStreams == 1 && stream.connected);
    expect(server.count('GET', '/v1/events'), 4);
    final next = stream.events.first;
    final clock = Stopwatch()..start();
    server.closeEventStreams();
    expect((await next).type, SfmServerEvent.reconnected);
    expect(clock.elapsed, lessThan(const Duration(milliseconds: 200))); // the first wait again
    expect(server.count('GET', '/v1/events'), 5);
  });

  test('changes to files reach the streams of their space as node.changed', () async {
    final other = server.seedUser(email: 'b@example.com');
    final stream = api.events();
    addTearDown(stream.stop);
    final seen = <Map<String, Object?>>[];
    stream.events.listen((e) => seen.add({'type': e.type, ...e.data})); // from the very start
    stream.start();
    await until(() => server.openEventStreams == 1);
    final docs = await api.nodes.createFolder(admin.rootId, 'Docs');
    final a = server.seedFile(admin, docs.id, 'a.txt', [1]);
    server.seedFile(admin, docs.id, 'a.txt', [2]);
    await api.nodes.rename(a.id, 'b.txt');
    await api.nodes.move(a.id, admin.rootId);
    await api.nodes.trash(docs.id);
    await api.nodes.restore(docs.id);
    await api.tags.setFileTags(a.id, [ApiTagInput(name: 'x')]);
    await api.files.setFavorite(a.id, true);
    await api.files.setFavorite(a.id, true); // no change, no event
    server.seedFile(other, other.rootId, 'c.txt', [3]); // another space
    await api.nodes.trash(a.id);
    await api.nodes.purge(a.id);
    await until(() => seen.length == 11);
    expect(seen.map((e) => (e['node_id'], e['op'])), [
      (docs.id, 'node_created'),
      (a.id, 'node_created'),
      (a.id, 'node_updated'),
      (a.id, 'node_updated'),
      (a.id, 'node_moved'),
      (docs.id, 'node_trashed'),
      (docs.id, 'node_restored'),
      (a.id, 'tags_changed'),
      (a.id, 'favorite_changed'),
      (a.id, 'node_trashed'),
      (a.id, 'node_purged'),
    ]);
    expect(seen.map((e) => (e['type'], e['space_id'])).toSet(), {('node.changed', admin.spaceId)});
    final seqs = seen.map((e) => e['seq']! as int).toList();
    expect(seqs, [...seqs]..sort());
    expect(seqs.toSet(), hasLength(11));
  });

  test('events arrive one by one over a real socket', () async {
    final remote = SfmApi(baseUrl: await server.serve(), tokens: MemoryTokenStore());
    addTearDown(remote.close);
    await signIn(remote);
    final stream = remote.events()..start();
    addTearDown(stream.stop);
    await until(() => server.openEventStreams == 1);
    final next = stream.events.first;
    server.emit('node.changed', {'seq': 1});
    expect(
      await next.timeout(const Duration(seconds: 2)),
      const SfmServerEvent('node.changed', {'seq': 1}),
    );
  });

  test('a quiet stream outlives the receive timeout of the calls', () async {
    final remote = SfmApi(
      baseUrl: await server.serve(),
      tokens: MemoryTokenStore(),
      receiveTimeout: const Duration(milliseconds: 100),
    );
    addTearDown(remote.close);
    await signIn(remote);
    final stream = remote.events()..start();
    addTearDown(stream.stop);
    await until(() => server.openEventStreams == 1);
    await Future<void>.delayed(const Duration(milliseconds: 400));
    final next = stream.events.first;
    server.emit('node.changed', {'seq': 2});
    expect(
      await next.timeout(const Duration(seconds: 2)),
      const SfmServerEvent('node.changed', {'seq': 2}),
    );
    expect(server.count('GET', '/v1/events'), 1);
  });

  test('stop does not wait out the backoff', () async {
    server.failNext('GET', '/v1/events', FakeResponse.problem(503, 'unavailable'));
    final stream = api.events(backoff: const [Duration(hours: 1)])..start();
    await until(() => server.count('GET', '/v1/events') == 1);
    await stream.stop().timeout(const Duration(seconds: 1));
  });

  test('the fake opens each stream with a connected comment', () async {
    final response = await api.authed.get<ResponseBody>(
      '/v1/events',
      options: Options(responseType: ResponseType.stream),
    );
    expect(utf8.decode(await response.data!.stream.first), ': connected\n\n');
    expect(response.headers.value('content-type'), 'text/event-stream');
  });
}
