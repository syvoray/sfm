// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:sfm_api/sfm_api.dart';

import '../../platform.dart';
import '../../providers.dart';
import '../cache/local_cache.dart';
import '../connection/local_address.dart';
import '../connection/server_address.dart';
import '../mapping.dart';
import '../models.dart';
import '../value.dart';

/// Where the app stands with the current server.
sealed class SessionState {
  const SessionState();
}

/// No server yet: the app asks for one.
final class NoServer extends SessionState {
  const NoServer();

  @override
  bool operator ==(Object other) => other is NoServer;

  @override
  int get hashCode => (NoServer).hashCode;

  @override
  String toString() => 'NoServer()';
}

/// The server has no account yet: the app creates its first admin.
final class NeedsSetup extends SessionState {
  const NeedsSetup(this.server);

  final ServerRecord server;

  @override
  bool operator ==(Object other) => other is NeedsSetup && other.server == server;

  @override
  int get hashCode => Object.hash(NeedsSetup, server);

  @override
  String toString() => 'NeedsSetup($server)';
}

final class SignedOut extends SessionState {
  const SignedOut(this.server, {this.reason});

  final ServerRecord server;
  final SessionEndReason? reason; // why the last session ended; null after an explicit sign-out

  @override
  bool operator ==(Object other) => other is SignedOut && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('SignedOut', _fields);

  Map<String, Object?> get _fields => {'server': server, 'reason': reason};
}

final class SignedIn extends SessionState {
  const SignedIn(this.server, this.user, {this.offline = false});

  final ServerRecord server;
  final SfmUser user;
  final bool offline; // the server could not be reached; the user and lists come from the cache

  @override
  bool operator ==(Object other) => other is SignedIn && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('SignedIn', _fields);

  Map<String, Object?> get _fields => {'server': server, 'user': user, 'offline': offline};
}

/// The refusals that end a session, by problem code.
const _endedBy = {
  'refresh_reused': SessionEndReason.refreshReused,
  'session_ended': SessionEndReason.sessionEnded,
  'invalid_refresh_token': SessionEndReason.invalidRefreshToken,
  'account_disabled': SessionEndReason.accountDisabled,
};

/// Connecting, setting up, signing in and out, and switching servers.
class SessionController extends AsyncNotifier<SessionState> {
  StreamSubscription<SessionEndReason>? _ends;
  Timer? _recheck; // offline: the next time the server is asked again
  StreamSubscription<void>? _answered; // offline: or as soon as it answers another call

  @override
  Future<SessionState> build() async {
    ref.onDispose(() {
      _ends?.cancel();
      _stopRecheck();
    });
    final connection = await ref.read(serverConnectionProvider.future);
    return _resolve(connection.current);
  }

  /// Probes, remembers the server as current and moves to NeedsSetup or SignedOut (SignedIn when
  /// it was known with tokens). Throws ConnectionFailure, httpNotAllowed included for http to a
  /// host that is not local (the screen checks too; this is the guard).
  Future<void> connect(Uri baseUrl) async {
    if (baseUrl.scheme != 'https' && !isLocalAddress(baseUrl.host)) {
      throw const ConnectionFailure(ConnectionProblem.httpNotAllowed);
    }
    final info = await probeServer(
      baseUrl,
      appVersion: ref.read(appVersionProvider),
      adapter: ref.read(apiAdapterProvider),
    );
    final server = await ref.read(serverConnectionProvider.notifier).add(baseUrl, info);
    state = AsyncData(await _resolve(server));
  }

  Future<void> createFirstAdmin({
    required String email,
    required String name,
    required String password,
  }) async {
    final cache = ref.read(localCacheProvider);
    final (server, api) = await _current();
    final session = await api.auth.createFirstAdmin(
      email: email,
      name: name,
      password: password,
      deviceName: _deviceName(),
      platform: platformToApi(ref.read(platformServicesProvider).platform),
    );
    state = AsyncData(await _signedIn(server, userFromApi(session.user), cache));
  }

  /// Throws SfmApiException (invalid_credentials, account_disabled, ...).
  Future<void> signIn({required String email, required String password}) async {
    final cache = ref.read(localCacheProvider);
    final (server, api) = await _current();
    final session = await api.auth.login(
      email: email,
      password: password,
      deviceName: _deviceName(),
      platform: platformToApi(ref.read(platformServicesProvider).platform),
    );
    state = AsyncData(await _signedIn(server, userFromApi(session.user), cache));
  }

  Future<void> signOut() async {
    final (server, api) = await _current();
    await api.auth.logout();
    state = AsyncData(SignedOut(server));
  }

  Future<void> switchServer(String serverId) async {
    await ref.read(serverConnectionProvider.notifier).select(serverId);
    state = AsyncData(await _resolve((await ref.read(serverConnectionProvider.future)).current));
  }

  Future<void> forgetServer(String serverId) async {
    await ref.read(serverConnectionProvider.notifier).forget(serverId);
    state = AsyncData(await _resolve((await ref.read(serverConnectionProvider.future)).current));
  }

  /// The state of server, from what the device has and what the server answers; listens to the
  /// end of the server's sessions from then on (an end during the answer is in the answer).
  Future<SessionState> _resolve(ServerRecord? server) async {
    // Not awaited: a broadcast subscription stops at once, and the future cancel returns belongs
    // to the root zone, which the fake clock of a widget test never runs.
    unawaited(_ends?.cancel());
    _ends = null;
    _stopRecheck();
    if (server == null) {
      return const NoServer();
    }
    final api = ref.read(apiProvider)!;
    final resolved = await _ask(server, api);
    _ends = api.sessionEnded.listen((reason) {
      state = AsyncData(
        SignedOut(server, reason: reason == SessionEndReason.signedOut ? null : reason),
      );
    });
    if (resolved case SignedIn(offline: true)) {
      _recheckLater(server, api, 0);
    }
    return resolved;
  }

  /// Offline, the server is asked again after each wait of offlineRecheckDelaysProvider until it
  /// answers, or at once when it answers another call (a pull to refresh). The answer (online, or
  /// the session ended meanwhile) replaces the state, unless the session moved on while it was
  /// asked (signed out, another server) or the app closed.
  void _recheckLater(ServerRecord server, SfmApi api, int tries) {
    final delays = ref.read(offlineRecheckDelaysProvider);
    _stopRecheck();
    Future<void> recheck() async {
      _stopRecheck();
      final again = await _ask(server, api);
      final now = ref.mounted ? state.value : null;
      if (now is! SignedIn || !now.offline || now.server.id != server.id) {
        return;
      }
      if (again case SignedIn(offline: true)) {
        _recheckLater(server, api, tries + 1);
      } else {
        state = AsyncData(again);
      }
    }

    _recheck = Timer(delays[min(tries, delays.length - 1)], () => unawaited(recheck()));
    _answered = api.answered.listen((_) => unawaited(recheck()));
  }

  void _stopRecheck() {
    _recheck?.cancel();
    _recheck = null;
    // Not awaited, as _ends above.
    unawaited(_answered?.cancel());
    _answered = null;
  }

  Future<SessionState> _ask(ServerRecord server, SfmApi api) async {
    final cache = ref.read(localCacheProvider); // before any wait: the app may close meanwhile
    if (!await api.auth.hasTokens()) {
      try {
        return await api.auth.setupNeeded() ? NeedsSetup(server) : SignedOut(server);
      } on SfmApiException {
        return SignedOut(server); // unreachable: the sign-in screen says so when it tries
      }
    }
    try {
      return await _signedIn(server, userFromApi(await api.auth.me()), cache);
    } on SfmApiException catch (e) {
      if (e.kind == SfmErrorKind.unauthenticated) {
        return SignedOut(server, reason: _endedBy[e.code]);
      }
      final user = e.isTransient ? await _cachedUser(server, cache) : null;
      return user == null ? SignedOut(server) : SignedIn(server, user, offline: true);
    }
  }

  /// The user saved at the last sign-in; null when none was saved or it cannot be read.
  Future<SfmUser?> _cachedUser(ServerRecord server, LocalCache cache) async {
    final cached = await cache.entry(server.id, 'me');
    try {
      return cached == null ? null : userFromJson(jsonDecode(cached.json) as Map<String, Object?>);
    } on Object {
      return null;
    }
  }

  /// Remembers the user for an offline start. When another account than the last one signs in
  /// here, the device first forgets the last account's data on this server: its transfers,
  /// downloads and saved lists are not the new account's to see.
  Future<SignedIn> _signedIn(ServerRecord server, SfmUser user, LocalCache cache) async {
    final last = await _cachedUser(server, cache);
    if (last != null && last.id != user.id) {
      if (ref.mounted && ref.read(transferManagerProvider.exists)) {
        await ref.read(transferManagerProvider).forgetAll();
      }
      await cache.clearServerData(server.id);
    }
    await cache.putEntry(server.id, 'me', jsonEncode(userToJson(user)));
    return SignedIn(server, user);
  }

  Future<(ServerRecord, SfmApi)> _current() async {
    final server = (await ref.read(serverConnectionProvider.future)).current;
    final api = ref.read(apiProvider);
    if (server == null || api == null) {
      throw StateError('no current server');
    }
    return (server, api);
  }

  String _deviceName() =>
      deviceNameFor(Platform.localHostname, ref.read(platformServicesProvider).platform);
}

/// The name the server shows for this device: its host name, or the platform's when the host
/// name says nothing (empty, or localhost as on Android).
String deviceNameFor(String hostname, SfmPlatform platform) {
  final host = hostname.trim();
  return host.isEmpty || host == 'localhost' ? platform.name : host;
}
