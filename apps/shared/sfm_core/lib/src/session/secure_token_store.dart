// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:convert';

import 'package:flutter_secure_storage/flutter_secure_storage.dart';
import 'package:sfm_api/sfm_api.dart';

/// On macOS the data-protection keychain needs a provisioning profile; the legacy keychain does
/// not (P10).
const FlutterSecureStorage defaultSecureStorage = FlutterSecureStorage(
  mOptions: MacOsOptions(usesDataProtectionKeychain: false),
);

/// Tokens of one server in the system's secure storage, under `sfm.tokens.<serverId>`.
class SecureTokenStore implements TokenStore {
  SecureTokenStore(this.serverId, {this._storage = defaultSecureStorage});

  final String serverId;
  final FlutterSecureStorage _storage;

  String get _key => 'sfm.tokens.$serverId';

  /// Null when nothing is stored, or when what is stored cannot be read (it is then signed out).
  @override
  Future<AuthTokens?> read() async {
    final json = await _storage.read(key: _key);
    if (json == null) {
      return null;
    }
    try {
      return AuthTokens.fromJson(jsonDecode(json) as Map<String, Object?>);
    } on Object {
      return null;
    }
  }

  @override
  Future<void> write(AuthTokens tokens) =>
      _storage.write(key: _key, value: jsonEncode(tokens.toJson()));

  @override
  Future<void> clear() => _storage.delete(key: _key);
}
