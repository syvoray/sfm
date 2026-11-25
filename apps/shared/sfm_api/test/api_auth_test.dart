// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/testing.dart';
import 'package:test/test.dart';

import 'support.dart';

void main() {
  late SfmFakeServer server;
  late MemoryTokenStore store;
  late SfmApi api;
  setUp(() {
    server = SfmFakeServer()..seedAdmin();
    store = MemoryTokenStore();
    api = apiFor(server, store);
  });
  tearDown(() async {
    api.close();
    await server.close();
  });

  test('every answer of the server is announced, whatever its status; a lost one is not', () async {
    var answers = 0;
    final sub = api.answered.listen((_) => answers++);
    addTearDown(sub.cancel);
    await api.serverInfo(); // 200, without a token
    await pumpEventQueue();
    expect(answers, 1);
    server.failNext('GET', '/v1/server-info', FakeResponse.problem(503, 'unavailable'));
    await expectLater(api.serverInfo(), throwsA(isA<SfmApiException>()));
    await pumpEventQueue();
    expect(answers, 2);
    await signIn(api);
    await pumpEventQueue();
    final signedIn = answers;
    await api.auth.me(); // with the token
    await pumpEventQueue();
    expect(answers, signedIn + 1);
    server.offline = true;
    await expectLater(api.auth.me(), throwsA(isA<SfmApiException>()));
    await pumpEventQueue();
    expect(answers, signedIn + 1);
  });

  test('login stores the tokens and authenticated calls carry them', () async {
    await signIn(api);
    final tokens = (await store.read())!;
    expect(tokens.accessExpiresAt, server.now.add(const Duration(minutes: 15)));
    expect((await api.auth.me()).email, 'admin@example.com');
    expect(
      server.requests.lastWhere((r) => r.uri.path == '/v1/me').header('authorization'),
      'Bearer ${tokens.accessToken}',
    );
    expect(
      server.requests.firstWhere((r) => r.uri.path == '/v1/auth/login').header('authorization'),
      isNull,
    );
  });

  test('concurrent requests after expiry share one refresh', () async {
    await signIn(api);
    server.expireAccessTokens();
    final users = await Future.wait([api.auth.me(), api.auth.me(), api.auth.me()]);
    expect(users.map((u) => u.email).toSet(), {'admin@example.com'});
    expect(server.count('POST', '/v1/auth/refresh'), 1);
  });

  test('a token about to expire is renewed before the request', () async {
    await signIn(api);
    server.advance(const Duration(minutes: 14, seconds: 40));
    await api.auth.me();
    expect(server.count('POST', '/v1/auth/refresh'), 1);
    expect(server.count('GET', '/v1/me'), 1);
  });

  test('a 503 during refresh keeps the session', () async {
    await signIn(api);
    final ended = <SessionEndReason>[];
    api.sessionEnded.listen(ended.add);
    server.expireAccessTokens();
    server.failNext('POST', '/v1/auth/refresh', FakeResponse.problem(503, 'unavailable'));
    await expectLater(api.auth.me(), throwsA(apiError(SfmErrorKind.unavailable)));
    expect(await store.read(), isNotNull);
    expect((await api.auth.me()).email, 'admin@example.com');
    expect(ended, isEmpty);
  });

  test('a lost connection during refresh keeps the session', () async {
    await signIn(api);
    server.expireAccessTokens();
    server.dropNext('POST', '/v1/auth/refresh');
    await expectLater(api.auth.me(), throwsA(apiError(SfmErrorKind.network)));
    expect(await store.read(), isNotNull);
  });

  test('a reused refresh token ends the session and clears the tokens', () async {
    await signIn(api);
    final other = apiFor(
      server,
      MemoryTokenStore(await store.read()),
    ); // a copy of the same session
    server.expireAccessTokens();
    await other.auth.me(); // generation 2
    server.advance(const Duration(seconds: 61));
    server.expireAccessTokens();
    await other.auth.me(); // generation 3: ours is two behind
    final ended = <SessionEndReason>[];
    api.sessionEnded.listen(ended.add);
    await expectLater(
      api.auth.me(),
      throwsA(apiError(SfmErrorKind.unauthenticated, 'refresh_reused')),
    );
    expect(await store.read(), isNull);
    await pumpEventQueue();
    expect(ended, [SessionEndReason.refreshReused]);
    other.close();
  });

  test('two processes renewing at the same time both keep the session', () async {
    await signIn(api);
    final second = apiFor(server, store); // another process sharing this device's store
    final ended = <SessionEndReason>[];
    api.sessionEnded.listen(ended.add);
    second.sessionEnded.listen(ended.add);
    server.expireAccessTokens();
    await Future.wait([api.auth.me(), second.auth.me()]);
    server.advance(const Duration(minutes: 1, seconds: 1));
    server.expireAccessTokens();
    expect((await api.auth.me()).email, 'admin@example.com');
    expect(ended, isEmpty);
    second.close();
  });

  test('logout clears the tokens even when the server is unreachable', () async {
    await signIn(api);
    final ended = <SessionEndReason>[];
    api.sessionEnded.listen(ended.add);
    server.offline = true;
    await api.auth.logout();
    expect(await store.read(), isNull);
    await pumpEventQueue();
    expect(ended, [SessionEndReason.signedOut]);
  });

  test('admin endpoints create users and report last_admin', () async {
    await signIn(api);
    final bob = await api.admin.createUser(
      email: 'bob@example.com',
      name: 'Bob',
      password: '12345678',
      role: ApiUserRole.user,
    );
    expect(bob.role, ApiUserRole.user);
    final me = await api.auth.me();
    await expectLater(
      api.admin.updateUser(me.id, role: ApiUserRole.user),
      throwsA(apiError(SfmErrorKind.conflict, 'last_admin')),
    );
    expect((await api.admin.users()).items.map((u) => u.email), [
      'admin@example.com',
      'bob@example.com',
    ]);
  });

  test('probe reads server-info without tokens and rejects other servers', () async {
    final info = await SfmApi.probe(Uri.parse('http://fake.test'), adapter: server.adapter());
    expect(info.features, ['files']);
    expect(server.requests.single.header('authorization'), isNull);
    await expectLater(
      SfmApi.probe(Uri.parse('http://router.lan'), adapter: _HtmlAdapter()),
      throwsA(apiError(SfmErrorKind.protocol, 'not_sfm')),
    );
  });

  test('requests waiting on a failing renewal share it and fail together', () async {
    // Away from the server with an expired token: one try for all of them, not one per request,
    // each the length of a connect timeout (the app opened offline would wait minutes).
    final server = SfmFakeServer()..seedAdmin();
    final adapter = _SlowFailingRefresh(server.adapter());
    final api = SfmApi(
      baseUrl: Uri.parse('http://fake.test'),
      tokens: MemoryTokenStore(),
      adapter: adapter,
      now: () => server.now,
    );
    await signIn(api);
    server.advance(const Duration(minutes: 16));
    var failed = 0;
    await Future.wait([
      for (var i = 0; i < 5; i++) api.auth.me().then<void>((_) {}, onError: (Object _) => failed++),
    ]);
    expect(adapter.refreshes, 1);
    expect(failed, 5);
    api.close();
  });
}

/// Fails every renewal after a while, as a connect timeout would; passes the rest on.
class _SlowFailingRefresh implements HttpClientAdapter {
  _SlowFailingRefresh(this._inner);

  final HttpClientAdapter _inner;
  int refreshes = 0;

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    if (options.uri.path == '/v1/auth/refresh') {
      refreshes++;
      await Future<void>.delayed(const Duration(milliseconds: 100));
      throw DioException.connectionTimeout(
        requestOptions: options,
        timeout: const Duration(milliseconds: 100),
      );
    }
    return _inner.fetch(options, requestStream, cancelFuture);
  }

  @override
  void close({bool force = false}) {}
}

/// Answers every request with a web page, like a router's admin interface would.
class _HtmlAdapter implements HttpClientAdapter {
  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async => ResponseBody.fromString(
    '<html>router</html>',
    200,
    headers: {
      'content-type': ['text/html'],
    },
  );
  @override
  void close({bool force = false}) {}
}
