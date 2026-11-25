// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:dio/dio.dart';
import 'package:sfm_api/models.dart';
import 'package:sfm_api/testing.dart';
import 'package:test/test.dart';

Dio fakeDio(SfmFakeServer server) =>
    Dio(BaseOptions(baseUrl: 'http://fake.test', validateStatus: (_) => true))
      ..httpClientAdapter = server.adapter();

Map<String, Object?> setupBody({String password = SfmFakeServer.defaultPassword}) => {
  'email': 'admin@example.com',
  'name': 'Admin',
  'password': password,
  'device_name': 'test',
  'platform': 'linux',
};

Future<Response<Object?>> login(Dio dio, String email) => dio.post(
  '/v1/auth/login',
  data: {
    'email': email,
    'password': SfmFakeServer.defaultPassword,
    'device_name': 'test',
    'platform': 'linux',
  },
);

String codeOf(Response<Object?> res) => (res.data! as Map)['code'] as String;

void main() {
  late SfmFakeServer server;
  late Dio dio;
  setUp(() {
    server = SfmFakeServer();
    dio = fakeDio(server);
  });
  tearDown(() => server.close());

  test('setup creates the first admin once', () async {
    expect((await dio.get('/v1/setup')).data, {'needed': true});
    final created = await dio.post('/v1/setup', data: setupBody());
    expect(created.statusCode, 201);
    final session = ApiAuthSession.fromJson(created.data! as Map<String, dynamic>);
    expect(session.user.role, ApiUserRole.admin);
    expect(session.tokenType.toString(), 'Bearer');
    expect(session.expiresIn, 900);
    final again = await dio.post('/v1/setup', data: setupBody());
    expect(again.statusCode, 409);
    expect(again.headers.value('content-type'), 'application/problem+json');
    expect(codeOf(again), 'setup_done');
    expect((await dio.get('/v1/setup')).data, {'needed': false});
  });

  test('a short password is refused with invalid_password', () async {
    final res = await dio.post('/v1/setup', data: setupBody(password: 'short'));
    expect(res.statusCode, 422);
    expect(codeOf(res), 'invalid_password');
  });

  test(
    'refresh rotates, tolerates the previous generation for 60 s and revokes on reuse',
    () async {
      server.seedAdmin();
      String refreshOf(Response<Object?> r) => (r.data! as Map)['refresh_token'] as String;
      Future<Response<Object?>> refresh(String token) =>
          dio.post('/v1/auth/refresh', data: {'refresh_token': token});
      final r1 = refreshOf(await login(dio, 'admin@example.com'));
      final r2 = refreshOf(await refresh(r1));
      expect(r2, isNot(r1));
      server.advance(const Duration(seconds: 30));
      final grace = await refresh(r1);
      expect(grace.statusCode, 200);
      expect(refreshOf(grace), r2);
      server.advance(const Duration(seconds: 31));
      final reuse = await refresh(r1);
      expect(reuse.statusCode, 401);
      expect(codeOf(reuse), 'refresh_reused');
      expect(codeOf(await refresh(r2)), 'session_ended');
      expect(codeOf(await refresh('garbage')), 'invalid_refresh_token');
    },
  );

  test('an expired access token is refused with invalid_token and a Bearer challenge', () async {
    server.seedAdmin();
    final token = (await login(dio, 'admin@example.com')).data! as Map;
    final auth = Options(headers: {'Authorization': 'Bearer ${token['access_token']}'});
    expect((await dio.get('/v1/me', options: auth)).statusCode, 200);
    server.expireAccessTokens();
    final expired = await dio.get('/v1/me', options: auth);
    expect(expired.statusCode, 401);
    expect(codeOf(expired), 'invalid_token');
    expect(expired.headers.value('www-authenticate'), 'Bearer');
    expect(codeOf(await dio.get('/v1/me')), 'unauthenticated');
  });

  test('injected faults hit only the next matching request', () async {
    server.failNext('GET', '/v1/server-info', FakeResponse.problem(503, 'unavailable'));
    expect((await dio.get('/v1/server-info')).statusCode, 503);
    expect((await dio.get('/v1/server-info')).statusCode, 200);
    server.dropNext('GET', '/v1/server-info');
    await expectLater(
      dio.get('/v1/server-info'),
      throwsA(isA<DioException>().having((e) => e.type, 'type', DioExceptionType.connectionError)),
    );
    expect(server.count('GET', '/v1/server-info'), 3);
  });

  test('the last admin cannot be demoted and e-mails are unique', () async {
    final admin = server.seedAdmin();
    final token = ((await login(dio, 'admin@example.com')).data! as Map)['access_token'];
    final auth = Options(headers: {'Authorization': 'Bearer $token'});
    final bob = {'email': 'bob@example.com', 'name': 'Bob', 'password': '12345678', 'role': 'user'};
    expect((await dio.post('/v1/admin/users', data: bob, options: auth)).statusCode, 201);
    final dup = await dio.post(
      '/v1/admin/users',
      data: {...bob, 'email': 'BOB@example.com'},
      options: auth,
    );
    expect(codeOf(dup), 'email_taken');
    final demote = await dio.patch(
      '/v1/admin/users/${admin.id}',
      data: {'role': 'user'},
      options: auth,
    );
    expect(demote.statusCode, 409);
    expect(codeOf(demote), 'last_admin');
  });

  test('serve answers the same API over a real socket', () async {
    final base = await server.serve();
    expect(base.host, '127.0.0.1');
    final res = await Dio().getUri<Map<String, dynamic>>(base.resolve('/v1/server-info'));
    expect(res.data!['features'], ['files']);
    expect(res.data!['limits'], {'max_upload_bytes': 53687091200});
  });
}
