// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// The tokens of one signed-in session.
class AuthTokens {
  const AuthTokens({
    required this.accessToken,
    required this.refreshToken,
    required this.accessExpiresAt,
  });

  factory AuthTokens.fromJson(Map<String, Object?> json) => AuthTokens(
    accessToken: json['access_token']! as String,
    refreshToken: json['refresh_token']! as String,
    accessExpiresAt: DateTime.parse(json['access_expires_at']! as String),
  );

  final String accessToken;
  final String refreshToken;
  final DateTime accessExpiresAt;

  Map<String, Object?> toJson() => {
    'access_token': accessToken,
    'refresh_token': refreshToken,
    'access_expires_at': accessExpiresAt.toUtc().toIso8601String(),
  };

  @override
  bool operator ==(Object other) =>
      other is AuthTokens &&
      other.accessToken == accessToken &&
      other.refreshToken == refreshToken &&
      other.accessExpiresAt.isAtSameMomentAs(accessExpiresAt);

  @override
  int get hashCode =>
      Object.hash(accessToken, refreshToken, accessExpiresAt.microsecondsSinceEpoch);

  @override
  String toString() => 'AuthTokens(access expires at $accessExpiresAt)'; // never the tokens
}

/// Where the tokens of one server live. sfm_core keeps them in the system's secure storage.
abstract interface class TokenStore {
  Future<AuthTokens?> read();
  Future<void> write(AuthTokens tokens);
  Future<void> clear();
}

/// A TokenStore in memory, for tests and for a process that keeps nothing.
class MemoryTokenStore implements TokenStore {
  MemoryTokenStore([AuthTokens? initial]) : _tokens = initial;

  AuthTokens? _tokens;

  @override
  Future<AuthTokens?> read() async => _tokens;

  @override
  Future<void> write(AuthTokens tokens) async => _tokens = tokens;

  @override
  Future<void> clear() async => _tokens = null;
}
