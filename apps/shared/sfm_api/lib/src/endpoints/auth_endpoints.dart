// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import '../api.dart';
import '../errors.dart';
import '../generated/generated.dart';
import '../token_refresh.dart';
import '../tokens.dart';

/// First admin, sign-in and -out, the signed-in account and its sessions.
class AuthEndpoints {
  AuthEndpoints(this._api);

  final SfmApi _api;

  static const _public = {'sfm.auth': false};

  Future<bool> setupNeeded() async =>
      (await _api.call(() => AuthApi(_api.plain).getSetupStatus(extra: _public))).needed;

  /// Creates the first admin and stores the tokens of its session.
  Future<ApiAuthSession> createFirstAdmin({
    required String email,
    required String name,
    required String password,
    String? locale,
    required String deviceName,
    required ApiPlatform platform,
  }) async => _store(
    await _api.call(
      () => AuthApi(_api.plain).createFirstAdmin(
        apiSetupRequest: ApiSetupRequest(
          email: email,
          name: name,
          password: password,
          locale: locale,
          deviceName: deviceName,
          platform: platform,
        ),
        extra: _public,
      ),
    ),
  );

  /// Signs in and stores the tokens of the new session.
  Future<ApiAuthSession> login({
    required String email,
    required String password,
    required String deviceName,
    required ApiPlatform platform,
  }) async => _store(
    await _api.call(
      () => AuthApi(_api.plain).login(
        apiLoginRequest: ApiLoginRequest(
          email: email,
          password: password,
          deviceName: deviceName,
          platform: platform,
        ),
        extra: _public,
      ),
    ),
  );

  /// Ends the session on the server when it can be reached; always clears the tokens and reports
  /// signedOut.
  Future<void> logout() async {
    try {
      if (await hasTokens()) {
        await _api.call(() => AuthApi(_api.authed).logout());
      }
    } on SfmApiException {
      // The server may be unreachable: the device signs out anyway.
    }
    await _api.tokens.clear();
    _api.reportEnded(SessionEndReason.signedOut);
  }

  Future<bool> hasTokens() async => await _api.tokens.read() != null;

  Future<ApiUser> me() => _api.call(() => AuthApi(_api.authed).getMe());

  Future<ApiUser> updateMe({
    String? name,
    String? locale,
    String? currentPassword,
    String? newPassword,
  }) => _api.call(
    () => AuthApi(_api.authed).updateMe(
      apiUpdateMeRequest: ApiUpdateMeRequest(
        name: name,
        locale: locale,
        currentPassword: currentPassword,
        newPassword: newPassword,
      ),
    ),
  );

  /// The one page GET /v1/me/sessions returns (the route takes no cursor).
  Future<List<ApiSession>> sessions() async =>
      (await _api.call(() => AuthApi(_api.authed).listSessions())).items;

  Future<void> revokeSession(String sessionId) =>
      _api.call(() => AuthApi(_api.authed).revokeSession(id: sessionId));

  Future<ApiAuthSession> _store(ApiAuthSession session) async {
    await _api.tokens.write(
      AuthTokens(
        accessToken: session.accessToken,
        refreshToken: session.refreshToken,
        accessExpiresAt: _api.now().add(Duration(seconds: session.expiresIn)),
      ),
    );
    return session;
  }
}
