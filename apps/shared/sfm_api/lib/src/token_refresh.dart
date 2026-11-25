// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:dio/dio.dart';

import 'errors.dart';
import 'generated/generated.dart';
import 'tokens.dart';

/// Why a session ended for good.
enum SessionEndReason {
  refreshReused,
  sessionEnded,
  invalidRefreshToken,
  accountDisabled,
  signedOut,
}

/// The refusals of a refresh that end the session, by problem code.
const _endingCodes = {
  'refresh_reused': SessionEndReason.refreshReused,
  'session_ended': SessionEndReason.sessionEnded,
  'invalid_refresh_token': SessionEndReason.invalidRefreshToken,
  'account_disabled': SessionEndReason.accountDisabled,
};

/// Renews the tokens of a store, one renewal at a time: callers that ask while one runs share it.
class TokenRefresher {
  TokenRefresher({
    required this._plain,
    required this._store,
    required this._now,
    required this._ended,
  });

  final Dio _plain; // a Dio without the auth interceptor
  final TokenStore _store;
  final DateTime Function() _now;
  final void Function(SessionEndReason reason) _ended;
  Future<AuthTokens>? _inFlight;

  /// Tokens newer than stale: the stored ones when another caller or process renewed them
  /// already, a renewal otherwise. A refusal that ends the session clears the store, reports the
  /// reason and fails with unauthenticated; any other failure keeps the tokens and fails as it is.
  Future<AuthTokens> refresh(AuthTokens stale) =>
      _inFlight ??= _run(stale).whenComplete(() => _inFlight = null);

  Future<AuthTokens> _run(AuthTokens stale) async {
    final stored = await _store.read();
    if (stored == null) {
      throw const SfmApiException(SfmErrorKind.unauthenticated, code: 'signed_out');
    }
    if (stored.refreshToken != stale.refreshToken) {
      return stored;
    }
    try {
      final response = await AuthApi(_plain).refreshSession(
        apiRefreshRequest: ApiRefreshRequest(refreshToken: stored.refreshToken),
        extra: {'sfm.auth': false},
      );
      final session = response.data!;
      final tokens = AuthTokens(
        accessToken: session.accessToken,
        refreshToken: session.refreshToken,
        accessExpiresAt: _now().add(Duration(seconds: session.expiresIn)),
      );
      await _store.write(tokens);
      return tokens;
    } on DioException catch (e) {
      final error = SfmApiException.from(e);
      final reason = error.status == 401 ? _endingCodes[error.code] : null;
      if (reason != null) {
        await _store.clear();
        _ended(reason);
      }
      throw error;
    }
  }
}

/// Puts the stored access token on every request not marked `extra: {'sfm.auth': false}`,
/// renewing it first when it expires within skew, and once more after a 401. Not a queued
/// interceptor: requests run side by side and share the refresher's one renewal, its failure
/// included (queued, each request would try again after the last one failed).
class AuthInterceptor extends Interceptor {
  AuthInterceptor({
    required this._store,
    required this._refresher,
    required this._plain,
    required this._now,
    required this._skew,
  });

  final TokenStore _store;
  final TokenRefresher _refresher;
  final Dio _plain; // repeats a request: the authenticated Dio would queue its errors behind ours
  final DateTime Function() _now;
  final Duration _skew;

  @override
  Future<void> onRequest(RequestOptions options, RequestInterceptorHandler handler) async {
    if (options.extra['sfm.auth'] == false) {
      return handler.next(options);
    }
    try {
      var tokens = await _store.read();
      if (tokens == null) {
        throw const SfmApiException(SfmErrorKind.unauthenticated, code: 'signed_out');
      }
      if (!_now().isBefore(tokens.accessExpiresAt.subtract(_skew))) {
        tokens = await _refresher.refresh(tokens);
      }
      _sign(options, tokens);
      handler.next(options);
    } on Object catch (e) {
      handler.reject(DioException(requestOptions: options, error: SfmApiException.from(e)));
    }
  }

  @override
  Future<void> onError(DioException err, ErrorInterceptorHandler handler) async {
    final options = err.requestOptions;
    if (err.response?.statusCode != 401 ||
        options.extra['sfm.auth'] == false ||
        options.extra['sfm.retried'] == true) {
      return handler.next(err);
    }
    try {
      final stored = await _store.read();
      if (stored == null) {
        return handler.next(err);
      }
      // Another process renewed already when the stored token is not the one this request used.
      final tokens = stored.accessToken != options.extra['sfm.token']
          ? stored
          : await _refresher.refresh(stored);
      _sign(options, tokens);
      options.extra['sfm.retried'] = true;
      handler.resolve(await _plain.fetch<Object?>(options));
    } on DioException catch (e) {
      handler.next(e);
    } on Object catch (e) {
      handler.next(DioException(requestOptions: options, error: SfmApiException.from(e)));
    }
  }

  void _sign(RequestOptions options, AuthTokens tokens) {
    options.headers['Authorization'] = 'Bearer ${tokens.accessToken}';
    options.extra['sfm.token'] = tokens.accessToken;
  }
}
