// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';

import 'support.dart';

void main() {
  late CoreHarness h;
  setUp(() async => h = await CoreHarness.create());
  tearDown(() => h.dispose());

  test('with no server the session asks to connect', () async {
    expect(await h.container().read(sessionControllerProvider.future), isA<NoServer>());
  });

  test('an empty server asks for setup, and setup signs in', () async {
    final c = h.container();
    await c.read(sessionControllerProvider.future);
    await c.read(sessionControllerProvider.notifier).connect(nas);
    expect(await c.read(sessionControllerProvider.future), isA<NeedsSetup>());
    await c
        .read(sessionControllerProvider.notifier)
        .createFirstAdmin(
          email: 'admin@example.com',
          name: 'Admin',
          password: SfmFakeServer.defaultPassword,
        );
    final state = await c.read(sessionControllerProvider.future) as SignedIn;
    expect(
      (state.user.email, state.user.isAdmin, state.offline, state.server.baseUrl),
      ('admin@example.com', true, false, nas),
    );
  });

  test('an app older than the server minimum cannot connect', () async {
    h.server.minClientVersion = '9.0.0';
    final c = h.container();
    await c.read(sessionControllerProvider.future);
    await expectLater(
      c.read(sessionControllerProvider.notifier).connect(nas),
      throwsA(
        isA<ConnectionFailure>().having((f) => (f.problem, f.minimumVersion), 'failure', (
          ConnectionProblem.appTooOld,
          '9.0.0',
        )),
      ),
    );
    expect(await c.read(sessionControllerProvider.future), isA<NoServer>());
  });

  test('a wrong password keeps the user signed out with the server code', () async {
    h.server.seedAdmin();
    final c = h.container();
    await c.read(sessionControllerProvider.future);
    await c.read(sessionControllerProvider.notifier).connect(nas);
    await expectLater(
      c
          .read(sessionControllerProvider.notifier)
          .signIn(email: 'admin@example.com', password: 'nope-nope'),
      throwsA(isA<SfmApiException>().having((e) => e.code, 'code', 'invalid_credentials')),
    );
    expect(await c.read(sessionControllerProvider.future), isA<SignedOut>());
  });

  test('startup with an unreachable server keeps the user signed in', () async {
    h.server.seedAdmin();
    final first = h.container();
    await signedIn(first);
    first.dispose();
    h.server.offline = true;
    final state = await h.container().read(sessionControllerProvider.future);
    expect(
      state,
      isA<SignedIn>().having((s) => (s.offline, s.user.email), 'state', (
        true,
        'admin@example.com',
      )),
    );
  });

  test('a session revoked on the server signs out with the reason', () async {
    final admin = h.server.seedAdmin();
    final c = h.container();
    await signedIn(c);
    h.server.revokeSessionsOf(admin);
    h.server.expireAccessTokens();
    await expectLater(c.read(apiProvider)!.auth.me(), throwsA(isA<SfmApiException>()));
    await pumpEventQueue();
    expect(
      await c.read(sessionControllerProvider.future),
      isA<SignedOut>().having((s) => s.reason, 'reason', SessionEndReason.sessionEnded),
    );
  });

  test('signing out clears the tokens and gives no reason', () async {
    h.server.seedAdmin();
    final c = h.container();
    await signedIn(c);
    await c.read(sessionControllerProvider.notifier).signOut();
    expect(
      await c.read(sessionControllerProvider.future),
      isA<SignedOut>().having((s) => s.reason, 'reason', isNull),
    );
    expect(await h.tokens.values.single.read(), isNull);
  });

  test('servers are remembered and each keeps its own session', () async {
    final other = SfmFakeServer()..seedAdmin();
    addTearDown(other.close);
    h.server.seedAdmin();
    h.adapter = _ByHost({'nas.local': h.server.adapter(), 'files.lan': other.adapter()});
    final c = h.container();
    await signedIn(c); // nas.local
    await c.read(sessionControllerProvider.notifier).connect(Uri.parse('http://files.lan'));
    expect(await c.read(sessionControllerProvider.future), isA<SignedOut>());
    final servers = (await c.read(serverConnectionProvider.future)).servers;
    expect(servers.map((s) => (s.baseUrl.host, s.current)), [
      ('files.lan', true),
      ('nas.local', false),
    ]);
    await c.read(sessionControllerProvider.notifier).switchServer(servers.last.id);
    expect(await c.read(sessionControllerProvider.future), isA<SignedIn>());
  });

  test(
    'another address that repeats a known instance id gets a new record and no tokens',
    () async {
      h.server.seedAdmin();
      final c = h.container();
      await signedIn(c); // http://nas.local:8080
      final first = (await c.read(serverConnectionProvider.future)).current!;
      final tokens = (await h.tokens[first.id]!.read())!;
      // The in-memory adapter answers for any host: here one that copied the instance id, which
      // server-info makes public.
      const other = 'files.other.example';
      await c.read(sessionControllerProvider.notifier).connect(Uri.parse('https://$other'));
      expect(await c.read(sessionControllerProvider.future), isA<SignedOut>());
      final servers = (await c.read(serverConnectionProvider.future)).servers;
      expect(servers.map((s) => (s.baseUrl.host, s.current)), [
        (other, true),
        ('nas.local', false),
      ]);
      final sent = h.server.requests.where((r) => r.uri.host == other).toList();
      expect(sent, isNotEmpty);
      expect(sent.where((r) => r.header('authorization') != null), isEmpty);
      expect(sent.where((r) => utf8.decode(r.body).contains(tokens.refreshToken)), isEmpty);
      // The same host on another scheme and port is another origin too.
      await c.read(sessionControllerProvider.notifier).connect(Uri.parse('https://nas.local'));
      expect(await c.read(sessionControllerProvider.future), isA<SignedOut>());
      final tls = h.server.requests.where((r) => r.uri.host == 'nas.local' && r.uri.port == 443);
      expect(tls, isNotEmpty);
      expect(tls.where((r) => r.header('authorization') != null), isEmpty);
      // The first keeps its session.
      expect((await h.tokens[first.id]!.read())!.refreshToken, tokens.refreshToken);
      await c.read(sessionControllerProvider.notifier).switchServer(first.id);
      expect(await c.read(sessionControllerProvider.future), isA<SignedIn>());
    },
  );

  test("another account signing in forgets the last account's data on this device", () async {
    final admin = h.server.seedAdmin();
    final kid = h.server.seedUser(email: 'kid@example.com');
    final c = h.container();
    await signedIn(c);
    final serverId = (await c.read(serverConnectionProvider.future)).current!.id;
    final a = h.server.seedFile(admin, admin.rootId, 'salary.pdf', [1, 2, 3]);
    final file = (await c.read(filesRepositoryProvider).file(a.id)).value;
    final m = c.read(transferManagerProvider);
    await m.download(file);
    await until(() => m.current.single.status == TransferStatus.completed);
    final session = c.read(sessionControllerProvider.notifier);
    Future<void> signInAs(String email) async {
      await session.signOut();
      await session.signIn(email: email, password: SfmFakeServer.defaultPassword);
    }

    await signInAs(admin.email); // the same account keeps its data
    expect(c.read(transferManagerProvider).current, hasLength(1));
    expect(await h.cache.downloadedPath(serverId, a.id, file.versionId), isNotNull);
    expect(await h.cache.entry(serverId, 'file:${a.id}'), isNotNull);
    await signInAs(kid.email);
    expect(c.read(transferManagerProvider).current, isEmpty);
    expect(await h.cache.transfers(serverId), isEmpty);
    expect(await h.cache.downloadedPath(serverId, a.id, file.versionId), isNull);
    expect(await h.cache.downloadsSize(), 0);
    expect(await h.cache.entry(serverId, 'file:${a.id}'), isNull);
    final me = (await c.read(sessionControllerProvider.future) as SignedIn).user;
    expect(me.email, kid.email);
  });

  test('adding the same address again keeps the record and its session', () async {
    h.server.seedAdmin();
    final c = h.container();
    await signedIn(c);
    final first = (await c.read(serverConnectionProvider.future)).current!;
    await c.read(sessionControllerProvider.notifier).connect(Uri.parse('http://NAS.local:8080/'));
    expect(await c.read(sessionControllerProvider.future), isA<SignedIn>());
    expect((await c.read(serverConnectionProvider.future)).servers.map((s) => s.id), [first.id]);
  });

  group('offline, the server is asked again', () {
    late FakeAccount admin;

    /// Signed in once, then started while the server cannot be reached.
    Future<ProviderContainer> offlineStart(List<Duration> delays) async {
      admin = h.server.seedAdmin();
      final first = h.container();
      await signedIn(first);
      first.dispose();
      h.server.offline = true;
      final c = h.container(extra: [offlineRecheckDelaysProvider.overrideWithValue(delays)]);
      addTearDown(c.dispose);
      expect((await c.read(sessionControllerProvider.future) as SignedIn).offline, isTrue);
      return c;
    }

    test('until it answers: then the session is online and events flow', () async {
      final c = await offlineStart(const [Duration(milliseconds: 10)]);
      final events = c.listen(eventStreamProvider, (_, _) {});
      addTearDown(events.close);
      final asked = h.server.count('GET', '/v1/me');
      await until(() => h.server.count('GET', '/v1/me') >= asked + 2); // still offline twice
      expect((c.read(sessionControllerProvider).value! as SignedIn).offline, isTrue);
      h.server.offline = false;
      await until(() => !(c.read(sessionControllerProvider).value! as SignedIn).offline);
      await until(() => h.server.openEventStreams == 1);
      final asking = h.server.count('GET', '/v1/me');
      await Future<void>.delayed(const Duration(milliseconds: 50));
      expect(h.server.count('GET', '/v1/me'), asking); // online: no more asking
    });

    test('at once when the server answers another call', () async {
      final c = await offlineStart(const [Duration(hours: 1)]);
      h.server.offline = false;
      await c.read(apiProvider)!.serverInfo(); // a pull to refresh, say
      await until(() => !(c.read(sessionControllerProvider).value! as SignedIn).offline);
    });

    test('waiting longer each time, the last wait repeating', () async {
      final c = await offlineStart(const [Duration(milliseconds: 10), Duration(hours: 1)]);
      final asked = h.server.count('GET', '/v1/me');
      await until(() => h.server.count('GET', '/v1/me') == asked + 1);
      await Future<void>.delayed(const Duration(milliseconds: 100));
      expect(h.server.count('GET', '/v1/me'), asked + 1);
      expect(c.read(sessionControllerProvider).value, isA<SignedIn>());
    });

    test('a session ended meanwhile is signed out with the reason', () async {
      final c = await offlineStart(const [Duration(milliseconds: 10)]);
      h.server.revokeSessionsOf(admin);
      h.server.offline = false;
      await until(() => c.read(sessionControllerProvider).value is SignedOut);
      expect(
        (c.read(sessionControllerProvider).value! as SignedOut).reason,
        SessionEndReason.sessionEnded,
      );
    });

    test('an answer that comes after the user moved on changes nothing', () async {
      final hold = _HoldMe(h.server.adapter());
      h.adapter = hold;
      final c = await offlineStart(const [Duration(milliseconds: 10)]);
      hold.holding = true;
      h.server.offline = false;
      await until(() => hold.held.isNotEmpty); // a recheck waits for its answer
      final id = (c.read(sessionControllerProvider).value! as SignedIn).server.id;
      await c.read(sessionControllerProvider.notifier).forgetServer(id);
      hold.release();
      await Future<void>.delayed(const Duration(milliseconds: 50));
      expect(c.read(sessionControllerProvider).value, const NoServer());
    });

    test('nor after the app closed', () async {
      final hold = _HoldMe(h.server.adapter());
      h.adapter = hold;
      final c = await offlineStart(const [Duration(milliseconds: 10)]);
      hold.holding = true;
      h.server.offline = false;
      await until(() => hold.held.isNotEmpty);
      c.dispose();
      hold.release();
      await Future<void>.delayed(const Duration(milliseconds: 50)); // an error fails the test
    });

    test('not after the user moved to another state', () async {
      final c = await offlineStart(const [Duration(milliseconds: 30)]);
      final id = (c.read(sessionControllerProvider).value! as SignedIn).server.id;
      await c.read(sessionControllerProvider.notifier).forgetServer(id);
      final asked = h.server.requests.length;
      h.server.offline = false;
      await Future<void>.delayed(const Duration(milliseconds: 100));
      expect(c.read(sessionControllerProvider).value, const NoServer());
      expect(h.server.requests.length, asked); // nothing asked any more
    });

    test('and no more once the app closed', () async {
      final c = await offlineStart(const [Duration(milliseconds: 30)]);
      c.dispose();
      final asked = h.server.requests.length;
      h.server.offline = false;
      await Future<void>.delayed(const Duration(milliseconds: 100)); // an error fails the test
      expect(h.server.requests.length, asked);
    });
  });

  test('probing tells unreachable, foreign and http-to-public servers apart', () async {
    final c = h.container();
    await c.read(sessionControllerProvider.future);
    Matcher failure(ConnectionProblem p) =>
        throwsA(isA<ConnectionFailure>().having((f) => f.problem, 'problem', p));
    h.server.offline = true;
    await expectLater(
      c.read(sessionControllerProvider.notifier).connect(nas),
      failure(ConnectionProblem.unreachable),
    );
    h.server.offline = false;
    h.server.failNext(
      'GET',
      '/v1/server-info',
      FakeResponse.text(200, '<html>router</html>', contentType: 'text/html'),
    );
    await expectLater(
      c.read(sessionControllerProvider.notifier).connect(nas),
      failure(ConnectionProblem.notSfm),
    );
    h.server.failNext('GET', '/v1/server-info', FakeResponse.problem(503, 'unavailable'));
    await expectLater(
      c.read(sessionControllerProvider.notifier).connect(nas),
      failure(ConnectionProblem.unreachable),
    );
    h.server.failNext('GET', '/v1/server-info', FakeResponse.problem(404, 'not_found'));
    await expectLater(
      c.read(sessionControllerProvider.notifier).connect(nas),
      failure(ConnectionProblem.notSfm),
    );
    await expectLater(
      c.read(sessionControllerProvider.notifier).connect(Uri.parse('http://files.example.com')),
      failure(ConnectionProblem.httpNotAllowed),
    );
    final v2 = FakeResponse.json(200, {
      'name': 'Syvoray File Master',
      'version': '9.0.0',
      'commit': 'x',
      'api_version': 'v2',
      'instance_id': h.server.instanceId,
      'min_client_version': '0.1.0',
      'features': <String>[],
      'limits': <String, int>{},
    });
    h.server.failNext('GET', '/v1/server-info', v2);
    await expectLater(
      c.read(sessionControllerProvider.notifier).connect(nas),
      failure(ConnectionProblem.notSfm),
    );
    expect(h.server.count('GET', '/v1/server-info'), 5); // the http one never left
    expect(await c.read(sessionControllerProvider.future), isA<NoServer>());
  });

  test('signing in tells the server this device and platform', () async {
    h.server.seedAdmin();
    final c = h.container();
    await signedIn(c);
    final session = (await c.read(apiProvider)!.auth.sessions()).single;
    final host = Platform.localHostname;
    expect(session.deviceName, host.isEmpty || host == 'localhost' ? 'android' : host);
    expect(session.platform, ApiPlatform.android);
  });

  test('a session ended while the app was closed starts signed out with the reason', () async {
    final admin = h.server.seedAdmin();
    final first = h.container();
    await signedIn(first);
    first.dispose();
    h.server.revokeSessionsOf(admin);
    final c = h.container();
    final ended = isA<SignedOut>().having((s) => s.reason, 'reason', SessionEndReason.sessionEnded);
    expect(await c.read(sessionControllerProvider.future), ended);
    await pumpEventQueue();
    expect(c.read(sessionControllerProvider).value, ended); // and it stays so
  });

  test('offline, a server never signed into is signed out; one with no cached user too', () async {
    h.server.seedAdmin();
    final c = h.container();
    await c.read(sessionControllerProvider.future);
    await c.read(sessionControllerProvider.notifier).connect(nas);
    c.dispose();
    h.server.offline = true;
    expect(await h.container().read(sessionControllerProvider.future), isA<SignedOut>());
    h.server.offline = false;
    final d = h.container();
    await signedIn(d);
    d.dispose();
    await h.cache.putEntry(h.tokens.keys.single, 'me', '{}'); // unreadable
    h.server.offline = true;
    expect(await h.container().read(sessionControllerProvider.future), isA<SignedOut>());
  });

  test('forgetting the current server drops its tokens and data and asks for a server', () async {
    h.server.seedAdmin();
    final c = h.container();
    await signedIn(c);
    final id = (await c.read(serverConnectionProvider.future)).current!.id;
    await c.read(sessionControllerProvider.notifier).forgetServer(id);
    expect(await c.read(sessionControllerProvider.future), isA<NoServer>());
    expect(await h.tokens[id]!.read(), isNull);
    expect(await h.cache.entry(id, 'me'), isNull);
    expect(c.read(apiProvider), isNull);
  });

  test('server info is kept for when the server cannot be reached', () async {
    h.server.seedAdmin();
    final c = h.container();
    expect(await c.read(serverInfoProvider.future), isNull);
    await signedIn(c);
    c.invalidate(serverInfoProvider);
    final online = await c.read(serverInfoProvider.future);
    expect(
      (online!.instanceId, online.maxUploadBytes),
      (h.server.instanceId, h.server.maxUploadBytes),
    );
    h.server.offline = true;
    c.invalidate(serverInfoProvider);
    expect(await c.read(serverInfoProvider.future), online);
  });

  test('events flow only while signed in and online', () async {
    h.server.seedAdmin();
    final c = h.container();
    final seen = <SfmServerEvent>[];
    c.listen(eventStreamProvider, (_, next) {
      if (next case AsyncData(:final value)) {
        seen.add(value);
      }
    }, fireImmediately: true);
    await c.read(sessionControllerProvider.future);
    expect(h.server.openEventStreams, 0);
    await signedIn(c);
    await until(() => h.server.openEventStreams == 1);
    h.server.emit('node.changed', {'seq': 1});
    await until(() => seen.isNotEmpty);
    expect(seen.single, const SfmServerEvent('node.changed', {'seq': 1}));
    await c.read(sessionControllerProvider.notifier).signOut();
    await until(() => h.server.openEventStreams == 0);
  });

  test(
    'a sign-out from anywhere gives no reason; only the network allows an offline start',
    () async {
      h.server.seedAdmin();
      final c = h.container();
      await signedIn(c);
      await c.read(apiProvider)!.auth.logout(); // not through the controller
      await pumpEventQueue();
      expect(
        c.read(sessionControllerProvider).value,
        isA<SignedOut>().having((s) => s.reason, 'reason', isNull),
      );
      await c
          .read(sessionControllerProvider.notifier)
          .signIn(email: 'admin@example.com', password: SfmFakeServer.defaultPassword);
      c.dispose();
      h.server.failNext('GET', '/v1/me', FakeResponse.problem(403, 'forbidden'));
      expect(await h.container().read(sessionControllerProvider.future), isA<SignedOut>());
    },
  );

  test('offline, nothing opens the event stream', () async {
    h.server.seedAdmin();
    final first = h.container();
    await signedIn(first);
    first.dispose();
    h.server.offline = true;
    final c = h.container();
    c.listen(eventStreamProvider, (_, _) {}, fireImmediately: true);
    expect(
      await c.read(sessionControllerProvider.future),
      isA<SignedIn>().having((s) => s.offline, 'offline', isTrue),
    );
    await Future<void>.delayed(const Duration(milliseconds: 50));
    expect(h.server.count('GET', '/v1/events'), 0);
  });

  test('server info errors other than the network are not hidden by the cached copy', () async {
    h.server.seedAdmin();
    final c = h.container();
    await signedIn(c);
    await c.read(serverInfoProvider.future);
    h.server.failNext('GET', '/v1/server-info', FakeResponse.problem(404, 'not_found'));
    c.invalidate(serverInfoProvider);
    await expectLater(c.read(serverInfoProvider.future), throwsA(isA<SfmApiException>()));
  });
}

/// Sends each request to the fake server of its host.
class _ByHost implements HttpClientAdapter {
  _ByHost(this.byHost);
  final Map<String, HttpClientAdapter> byHost;
  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) => byHost[options.uri.host]!.fetch(options, requestStream, cancelFuture);
  @override
  void close({bool force = false}) {}
}

/// The fake's answers, with GET /v1/me held while holding is set.
class _HoldMe implements HttpClientAdapter {
  _HoldMe(this._inner);

  final HttpClientAdapter _inner;
  final List<Completer<void>> held = [];
  bool holding = false;

  void release() {
    holding = false;
    for (final c in held) {
      c.complete();
    }
  }

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    if (holding && options.uri.path == '/v1/me') {
      final wait = Completer<void>();
      held.add(wait);
      await wait.future;
    }
    return _inner.fetch(options, requestStream, cancelFuture);
  }

  @override
  void close({bool force = false}) => _inner.close(force: force);
}
