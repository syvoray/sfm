// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import '../generated/generated.dart';
import 'fake_router.dart';
import 'fake_server.dart';

/// An account of the fake server, with its personal space and that space's root folder.
class FakeAccount {
  FakeAccount._({
    required this.id,
    required this.email,
    required this._name,
    required this._role,
    required this._password,
    required this._locale,
    required this.spaceId,
    required this.rootId,
    required this.createdAt,
  });

  final String id;
  final String email;
  final String spaceId; // the personal space
  final String rootId; // its root folder
  final DateTime createdAt;
  String _name;
  String _role;
  String _password;
  String _locale;
  bool _disabled = false;

  String get name => _name;
  String get role => _role; // admin | user
  bool get disabled => _disabled;
  String get locale => _locale;
}

class _Session {
  _Session({
    required this.id,
    required this.account,
    required this.deviceName,
    required this.platform,
    required this.createdAt,
    required this.expiresAt,
  }) : lastUsedAt = createdAt;

  final String id;
  final FakeAccount account;
  final String deviceName;
  final String platform;
  final DateTime createdAt;
  DateTime lastUsedAt;
  DateTime expiresAt;
  int generation = 1;
  int? previous; // the generation before the last rotation
  DateTime? rotatedAt;
  bool revoked = false;
}

/// The accounts, sessions and tokens of the fake server, and their routes (P02 part A).
class FakeAccounts {
  FakeAccounts(this._server);

  final SfmFakeServer _server;
  final List<FakeAccount> _accounts = [];
  final Map<String, _Session> _sessions = {};
  final Map<String, ({_Session session, DateTime expiresAt})> _access = {};
  final List<void Function(FakeAccount account)> _created = [];
  int _accessSerial = 0;

  static const _sessionLifetime = Duration(days: 30);
  static const _refreshGrace = Duration(seconds: 60);

  /// Every account, in creation order.
  List<FakeAccount> get all => List.unmodifiable(_accounts);

  FakeAccount? byEmail(String email) {
    final key = email.trim().toLowerCase();
    for (final a in _accounts) {
      if (a.email.toLowerCase() == key) {
        return a;
      }
    }
    return null;
  }

  FakeAccount? byId(String id) {
    for (final a in _accounts) {
      if (a.id == id) {
        return a;
      }
    }
    return null;
  }

  /// Creates an account with its personal space and root folder, as P02's OnUserCreated hook does.
  FakeAccount create({
    required String email,
    required String name,
    required String password,
    required bool admin,
    required String locale,
  }) {
    final account = FakeAccount._(
      id: _server.newId(),
      email: email.trim(),
      name: name,
      role: admin ? 'admin' : 'user',
      password: password,
      locale: locale,
      spaceId: _server.newId(),
      rootId: _server.newId(),
      createdAt: _server.now,
    );
    _accounts.add(account);
    for (final hook in _created) {
      hook(account);
    }
    return account;
  }

  /// The device name a session signed in with; null for an unknown session.
  String? deviceNameOf(String sessionId) => _sessions[sessionId]?.deviceName;

  /// Runs hook for every account created from now on, as P02's OnUserCreated hooks do.
  void onCreated(void Function(FakeAccount account) hook) => _created.add(hook);

  void expireAccessTokens() {
    for (final token in _access.keys.toList()) {
      _access[token] = (session: _access[token]!.session, expiresAt: _server.now);
    }
  }

  void revokeSessionsOf(FakeAccount account) {
    for (final s in _sessions.values) {
      if (s.account == account) {
        s.revoked = true;
      }
    }
  }

  /// The caller of the request's bearer token, or the 401 to answer.
  (FakeCaller?, FakeResponse?) authenticate(FakeRequest request) {
    final header = request.header('authorization') ?? '';
    if (!header.startsWith('Bearer ')) {
      return (null, _unauthorized('unauthenticated', 'sign in to continue'));
    }
    final grant = _access[header.substring('Bearer '.length).trim()];
    if (grant == null || !_server.now.isBefore(grant.expiresAt)) {
      return (null, _unauthorized('invalid_token', 'the access token is not valid'));
    }
    final session = grant.session;
    if (session.revoked || session.account.disabled || !_server.now.isBefore(session.expiresAt)) {
      return (null, _unauthorized('session_ended', 'the session has ended'));
    }
    return (FakeCaller(session.account, session.id), null);
  }

  FakeResponse _unauthorized(String code, String detail) =>
      FakeResponse.problem(401, code, detail: detail, headers: {'www-authenticate': 'Bearer'});

  void register(FakeRouter router) {
    router
      ..add('GET', '/v1/setup', (_, _) => FakeResponse.json(200, {'needed': _accounts.isEmpty}))
      ..add('POST', '/v1/setup', (r, _) => _setup(r))
      ..add('POST', '/v1/auth/login', (r, _) => _login(r))
      ..add('POST', '/v1/auth/refresh', (r, _) => _refresh(r))
      ..add(
        'POST',
        '/v1/auth/logout',
        (r, _) => _server.authorized(r, (c) {
          _sessions[c.sessionId]?.revoked = true;
          return FakeResponse(204);
        }),
      )
      ..add(
        'GET',
        '/v1/me',
        (r, _) => _server.authorized(r, (c) => FakeResponse.json(200, _user(c.account).toJson())),
      )
      ..add('PATCH', '/v1/me', (r, _) => _server.authorized(r, (c) => _updateMe(r, c)))
      ..add('GET', '/v1/me/sessions', (r, _) => _server.authorized(r, (c) => _listSessions(r, c)))
      ..add(
        'DELETE',
        '/v1/me/sessions/{id}',
        (r, p) => _server.authorized(r, (c) {
          final s = _sessions[p['id']];
          if (s == null || s.account != c.account || s.revoked) {
            return FakeResponse.problem(404, 'session_not_found');
          }
          s.revoked = true;
          return FakeResponse(204);
        }),
      )
      ..add(
        'GET',
        '/v1/admin/users',
        (r, _) => _server.authorized(r, (_) => _listUsers(r), admin: true),
      )
      ..add(
        'POST',
        '/v1/admin/users',
        (r, _) => _server.authorized(r, (c) => _createUser(r, c), admin: true),
      )
      ..add(
        'PATCH',
        '/v1/admin/users/{id}',
        (r, p) => _server.authorized(r, (_) => _updateUser(r, p['id']!), admin: true),
      );
  }

  FakeResponse _setup(FakeRequest r) {
    if (_accounts.isNotEmpty) {
      return FakeResponse.problem(409, 'setup_done', detail: 'the first admin exists already');
    }
    final body = r.jsonObject();
    if (body == null) {
      return FakeResponse.badRequest();
    }
    final invalid = _checkNew(body['email'], body['password']);
    if (invalid != null) {
      return invalid;
    }
    final account = create(
      email: body['email'] as String,
      name: (body['name'] as String?) ?? '',
      password: body['password'] as String,
      admin: true,
      locale: (body['locale'] as String?) ?? 'en',
    );
    return FakeResponse.json(201, _signIn(account, body).toJson());
  }

  FakeResponse _login(FakeRequest r) {
    final body = r.jsonObject();
    if (body == null || body['email'] is! String || body['password'] is! String) {
      return FakeResponse.badRequest();
    }
    final account = byEmail(body['email'] as String);
    if (account == null || account._password != body['password']) {
      return FakeResponse.problem(401, 'invalid_credentials', detail: 'wrong e-mail or password');
    }
    if (account.disabled) {
      return FakeResponse.problem(401, 'account_disabled', detail: 'this account is disabled');
    }
    return FakeResponse.json(200, _signIn(account, body).toJson());
  }

  ApiAuthSession _signIn(FakeAccount account, Map<String, Object?> body) {
    final session = _Session(
      id: _server.newId(),
      account: account,
      deviceName: (body['device_name'] as String?) ?? '',
      platform: (body['platform'] as String?) ?? 'other',
      createdAt: _server.now,
      expiresAt: _server.now.add(_sessionLifetime),
    );
    _sessions[session.id] = session;
    return _authSession(session);
  }

  ApiAuthSession _authSession(_Session session) {
    final access = 'sfa.${session.id}.${++_accessSerial}';
    _access[access] = (session: session, expiresAt: _server.now.add(_server.accessTtl));
    return ApiAuthSession(
      accessToken: access,
      refreshToken: 'sfr.${session.id}.${session.generation}',
      tokenType: ApiAuthSessionTokenTypeEnum.bearer,
      expiresIn: _server.accessTtl.inSeconds,
      user: _user(session.account),
      session: _session(session, current: true),
    );
  }

  FakeResponse _refresh(FakeRequest r) {
    final token = r.jsonObject()?['refresh_token'];
    final parts = token is String ? token.split('.') : const <String>[];
    final session = parts.length == 3 && parts[0] == 'sfr' ? _sessions[parts[1]] : null;
    final generation = parts.length == 3 ? int.tryParse(parts[2]) : null;
    if (session == null || generation == null) {
      return _unauthorized('invalid_refresh_token', 'the refresh token is not valid');
    }
    if (session.revoked || session.account.disabled || !_server.now.isBefore(session.expiresAt)) {
      return _unauthorized('session_ended', 'the session has ended');
    }
    if (generation == session.generation) {
      session
        ..previous = session.generation
        ..generation += 1
        ..rotatedAt = _server.now
        ..lastUsedAt = _server.now;
      return FakeResponse.json(200, _authSession(session).toJson());
    }
    final rotated = session.rotatedAt;
    if (generation == session.previous &&
        rotated != null &&
        !_server.now.isAfter(rotated.add(_refreshGrace))) {
      // Two clients raced: the late one gets the current generation and a new access token.
      return FakeResponse.json(200, _authSession(session).toJson());
    }
    session.revoked = true;
    return _unauthorized('refresh_reused', 'the refresh token was used already; the session ended');
  }

  FakeResponse _updateMe(FakeRequest r, FakeCaller c) {
    final body = r.jsonObject();
    if (body == null) {
      return FakeResponse.badRequest();
    }
    final account = c.account;
    final next = body['new_password'];
    if (next != null) {
      final current = body['current_password'];
      if (current is! String) {
        return FakeResponse.problem(422, 'current_password_required');
      }
      if (current != account._password) {
        return FakeResponse.problem(422, 'wrong_password');
      }
      if (next is! String || next.length < 8) {
        return FakeResponse.problem(422, 'invalid_password', detail: 'at least 8 characters');
      }
      account._password = next;
    }
    if (body['name'] case final String name) {
      account._name = name;
    }
    if (body['locale'] case final String locale) {
      account._locale = locale;
    }
    return FakeResponse.json(200, _user(account).toJson());
  }

  FakeResponse _listSessions(FakeRequest r, FakeCaller c) {
    final mine = _sessions.values
        .where((s) => s.account == c.account && !s.revoked && _server.now.isBefore(s.expiresAt))
        .map((s) => _session(s, current: s.id == c.sessionId))
        .toList();
    final (items, next) = page(r, mine);
    return FakeResponse.json(200, ApiSessionPage(items: items, nextCursor: next).toJson());
  }

  FakeResponse _listUsers(FakeRequest r) {
    final (items, next) = page(r, _accounts.map(_user).toList());
    return FakeResponse.json(200, ApiUserPage(items: items, nextCursor: next).toJson());
  }

  FakeResponse _createUser(FakeRequest r, FakeCaller c) {
    final body = r.jsonObject();
    if (body == null || body['role'] is! String) {
      return FakeResponse.badRequest();
    }
    final invalid = _checkNew(body['email'], body['password']);
    if (invalid != null) {
      return invalid;
    }
    final account = create(
      email: body['email'] as String,
      name: (body['name'] as String?) ?? '',
      password: body['password'] as String,
      admin: body['role'] == 'admin',
      locale: (body['locale'] as String?) ?? c.account.locale,
    );
    return FakeResponse.json(201, _user(account).toJson());
  }

  FakeResponse _updateUser(FakeRequest r, String id) {
    final account = byId(id);
    if (account == null) {
      return FakeResponse.problem(404, 'user_not_found');
    }
    final body = r.jsonObject();
    if (body == null) {
      return FakeResponse.badRequest();
    }
    final demoted = body['role'] != null && body['role'] != 'admin';
    final disabled = body['disabled'] == true;
    final activeAdmins = _accounts.where((a) => a.role == 'admin' && !a.disabled).length;
    if (account.role == 'admin' &&
        !account.disabled &&
        (demoted || disabled) &&
        activeAdmins <= 1) {
      return FakeResponse.problem(409, 'last_admin', detail: 'keep at least one active admin');
    }
    if (body['password'] != null) {
      final password = body['password'];
      if (password is! String || password.length < 8) {
        return FakeResponse.problem(422, 'invalid_password', detail: 'at least 8 characters');
      }
      account._password = password;
    }
    if (body['role'] case final String role) {
      account._role = role == 'admin' ? 'admin' : 'user';
    }
    if (body['name'] case final String name) {
      account._name = name;
    }
    if (body['locale'] case final String locale) {
      account._locale = locale;
    }
    if (body['disabled'] case final bool d) {
      account._disabled = d;
      if (d) {
        revokeSessionsOf(account);
      }
    }
    return FakeResponse.json(200, _user(account).toJson());
  }

  /// The problem for a new account's e-mail and password, or null when both are valid.
  FakeResponse? _checkNew(Object? email, Object? password) {
    if (email is! String || !email.contains('@')) {
      return FakeResponse.problem(422, 'invalid_email', detail: 'not an e-mail address');
    }
    if (password is! String || password.length < 8) {
      return FakeResponse.problem(422, 'invalid_password', detail: 'at least 8 characters');
    }
    if (byEmail(email) != null) {
      return FakeResponse.problem(409, 'email_taken', detail: 'another account has this e-mail');
    }
    return null;
  }

  ApiUser _user(FakeAccount a) => ApiUser(
    id: a.id,
    email: a.email,
    name: a.name,
    role: a.role == 'admin' ? ApiUserRole.admin : ApiUserRole.user,
    locale: a.locale,
    disabled: a.disabled,
    createdAt: a.createdAt,
  );

  ApiSession _session(_Session s, {required bool current}) => ApiSession(
    id: s.id,
    deviceName: s.deviceName,
    platform: ApiPlatform.values.firstWhere(
      (p) => p.value == s.platform,
      orElse: () => ApiPlatform.other,
    ),
    createdAt: s.createdAt,
    lastUsedAt: s.lastUsedAt,
    expiresAt: s.expiresAt,
    current: current,
  );
}

/// One page of items by the request's limit (default 50) and opaque cursor (an offset); the
/// cursor of the next page, null on the last.
(List<T>, String?) page<T>(FakeRequest r, List<T> all) {
  final limit = int.tryParse(r.uri.queryParameters['limit'] ?? '') ?? 50;
  final from = int.tryParse(r.uri.queryParameters['cursor'] ?? '') ?? 0;
  final to = (from + limit).clamp(0, all.length);
  return (all.sublist(from.clamp(0, all.length), to), to < all.length ? '$to' : null);
}
