// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';

import 'ai/routes.dart';
import 'screens/admin/users_screen.dart';
import 'screens/browse/browse_screen.dart';
import 'screens/connect/connect_screen.dart';
import 'screens/favorites/favorites_screen.dart';
import 'screens/file/file_detail_screen.dart';
import 'screens/home/home_screen.dart';
import 'screens/login/login_screen.dart';
import 'screens/settings/settings_screen.dart';
import 'screens/setup/setup_screen.dart';
import 'screens/transfers/transfers_screen.dart';
import 'screens/trash/trash_screen.dart';
import 'shell/app_shell.dart';

/// The app's routes; the session decides where a location goes (redirectFor) and the router
/// looks again whenever the session changes.
final routerProvider = Provider<GoRouter>((ref) {
  final changes = ValueNotifier<int>(0);
  ref.listen(sessionControllerProvider, (_, _) => changes.value++);
  final router = GoRouter(
    initialLocation: '/home',
    refreshListenable: changes,
    redirect: (context, state) => redirectFor(ref.read(sessionControllerProvider), state.uri),
    routes: [
      GoRoute(path: '/connect', builder: (context, state) => const ConnectScreen()),
      GoRoute(path: '/setup', builder: (context, state) => const SetupScreen()),
      GoRoute(path: '/login', builder: (context, state) => const LoginScreen()),
      StatefulShellRoute.indexedStack(
        builder: (context, state, shell) => AppShell(shell: shell),
        branches: [
          StatefulShellBranch(
            routes: [
              GoRoute(path: '/home', builder: (context, state) => const HomeScreen()),
              ...aiHomeBranchRoutes(),
            ],
          ),
          StatefulShellBranch(
            initialLocation: '/browse/root',
            routes: [
              GoRoute(
                path: '/browse/:nodeId',
                builder: (context, state) => BrowseScreen(nodeId: state.pathParameters['nodeId']!),
              ),
              GoRoute(
                path: '/file/:nodeId',
                builder: (context, state) => FileDetailScreen(
                  args: FileRouteArgs.fromUri(state.pathParameters['nodeId']!, state.uri),
                ),
              ),
            ],
          ),
          StatefulShellBranch(
            routes: [
              GoRoute(path: '/favorites', builder: (context, state) => const FavoritesScreen()),
            ],
          ),
          StatefulShellBranch(
            routes: [GoRoute(path: '/trash', builder: (context, state) => const TrashScreen())],
          ),
          StatefulShellBranch(
            routes: [
              GoRoute(path: '/transfers', builder: (context, state) => const TransfersScreen()),
            ],
          ),
          StatefulShellBranch(
            routes: [
              GoRoute(path: '/settings', builder: (context, state) => const SettingsScreen()),
            ],
          ),
          StatefulShellBranch(
            routes: [
              GoRoute(path: '/admin/users', builder: (context, state) => const UsersScreen()),
              ...aiAdminBranchRoutes(),
            ],
          ),
        ],
      ),
    ],
  );
  ref.onDispose(() {
    router.dispose();
    changes.dispose();
  });
  return router;
});

/// Where the session sends a location; null keeps it. No value yet: null (the app shows a
/// splash). NoServer -> /connect; NeedsSetup -> /setup (or /connect); SignedOut -> /login (or
/// /connect); SignedIn at /connect (without ?add=1), /setup or /login -> /home; SignedIn non-admin
/// at /admin/... -> /home; an error -> /connect.
String? redirectFor(AsyncValue<SessionState> session, Uri location) {
  final path = location.path;
  String? to(String target) => path == target ? null : target;
  final state = session.value;
  if (state == null) {
    return session.hasError ? to('/connect') : null;
  }
  return switch (state) {
    NoServer() => to('/connect'),
    NeedsSetup() => path == '/connect' ? null : to('/setup'),
    SignedOut() => path == '/connect' ? null : to('/login'),
    SignedIn(:final user) => switch (path) {
      '/connect' => location.queryParameters['add'] == '1' ? null : '/home',
      '/setup' || '/login' => '/home',
      _ when path.startsWith('/admin') && !user.isAdmin => '/home',
      _ => null,
    },
  };
}

/// The query of /file/:nodeId: tab, page (PDF, 1-based) and t (media position in milliseconds).
class FileRouteArgs {
  const FileRouteArgs({required this.nodeId, this.tab, this.page, this.position});

  /// Values that are not positive integers are ignored.
  factory FileRouteArgs.fromUri(String nodeId, Uri uri) {
    int? positive(String? value) {
      final n = int.tryParse(value ?? '');
      return n != null && n > 0 ? n : null;
    }

    final query = uri.queryParameters;
    final t = positive(query['t']);
    return FileRouteArgs(
      nodeId: nodeId,
      tab: query['tab'],
      page: positive(query['page']),
      position: t == null ? null : Duration(milliseconds: t),
    );
  }

  final String nodeId;
  final String? tab;
  final int? page;
  final Duration? position;

  /// `/file/<id>?tab=...&page=...&t=...`, without the query when there is nothing in it.
  String toLocation() {
    final query = {
      'tab': ?tab,
      if (page != null) 'page': '$page',
      if (position != null) 't': '${position!.inMilliseconds}',
    };
    return Uri(path: '/file/$nodeId', queryParameters: query.isEmpty ? null : query).toString();
  }

  /// Set by the file detail screen for its tabs.
  static FileRouteArgs? of(BuildContext context) =>
      context.dependOnInheritedWidgetOfExactType<FileRouteScope>()?.args;
}

/// Hands the route's FileRouteArgs to the tabs of the file detail screen.
class FileRouteScope extends InheritedWidget {
  const FileRouteScope({super.key, required this.args, required super.child});

  final FileRouteArgs args;

  @override
  bool updateShouldNotify(FileRouteScope oldWidget) =>
      oldWidget.args.toLocation() != args.toLocation();
}
