// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'fake_server.dart';

/// Handles one request of a fake route; params holds the path's named parts, decoded.
typedef FakeHandler = FutureOr<FakeResponse> Function(
  FakeRequest request,
  Map<String, String> params,
);

/// The routes of the fake server: a method and a path pattern such as `/v1/nodes/{id}/children`.
class FakeRouter {
  final List<_Route> _routes = [];

  /// Adds a route. A later route with the same method and pattern is never reached.
  void add(String method, String pattern, FakeHandler handler) {
    final regex = StringBuffer('^');
    var at = 0;
    for (final m in RegExp(r'\{(\w+)\}').allMatches(pattern)) {
      regex
        ..write(RegExp.escape(pattern.substring(at, m.start)))
        ..write('(?<${m[1]}>[^/]+)');
      at = m.end;
    }
    regex
      ..write(RegExp.escape(pattern.substring(at)))
      ..write(r'$');
    _routes.add(_Route(method.toUpperCase(), RegExp(regex.toString()), handler));
  }

  /// The response of the route that matches; 405 method_not_allowed for a known path with
  /// another method, 404 not_found for an unknown path.
  Future<FakeResponse> handle(FakeRequest request) async {
    var known = false;
    for (final route in _routes) {
      final m = route.pattern.firstMatch(request.uri.path);
      if (m == null) {
        continue;
      }
      known = true;
      if (route.method != request.method) {
        continue;
      }
      final params = {
        for (final name in m.groupNames) name: Uri.decodeComponent(m.namedGroup(name)!),
      };
      return await route.handler(request, params);
    }
    return known
        ? FakeResponse.problem(405, 'method_not_allowed')
        : FakeResponse.problem(404, 'not_found');
  }
}

class _Route {
  _Route(this.method, this.pattern, this.handler);
  final String method;
  final RegExp pattern;
  final FakeHandler handler;
}
