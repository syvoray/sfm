// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import '../api.dart';
import '../generated/generated.dart';

/// The administration of users, and the queue.
class AdminEndpoints {
  AdminEndpoints(this._api);

  final SfmApi _api;

  /// The background jobs by kind, and why the parked ones wait (P02 part B).
  Future<ApiQueueStats> queueStats() => _api.call(() => AdminApi(_api.authed).getQueueStats());

  Future<ApiUserPage> users({String? cursor, int limit = 50}) =>
      _api.call(() => AdminApi(_api.authed).listUsers(limit: limit, cursor: cursor));

  Future<ApiUser> createUser({
    required String email,
    required String name,
    required String password,
    required ApiUserRole role,
    String? locale,
  }) => _api.call(
    () => AdminApi(_api.authed).createUser(
      apiCreateUserRequest: ApiCreateUserRequest(
        email: email,
        name: name,
        password: password,
        role: role,
        locale: locale,
      ),
    ),
  );

  Future<ApiUser> updateUser(
    String id, {
    String? name,
    ApiUserRole? role,
    String? locale,
    bool? disabled,
    String? password,
  }) => _api.call(
    () => AdminApi(_api.authed).updateUser(
      id: id,
      apiUpdateUserRequest: ApiUpdateUserRequest(
        name: name,
        role: role,
        locale: locale,
        disabled: disabled,
        password: password,
      ),
    ),
  );
}
