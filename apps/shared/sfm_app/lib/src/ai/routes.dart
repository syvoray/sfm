// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:go_router/go_router.dart';

import '../ask/ask_screen.dart';
import '../search/search_screen.dart';
import 'admin/ai_admin_screen.dart';
import 'admin/index_screen.dart';
import 'admin/queue_screen.dart';
import 'admin/taxonomy_screen.dart';
import 'admin/usage_screen.dart';
import 'setup/setup_wizard.dart';

/// /search (q) and /ask (q), in the Home branch.
List<RouteBase> aiHomeBranchRoutes() => [
  GoRoute(
    path: '/search',
    builder: (context, state) => SearchScreen(query: state.uri.queryParameters['q'] ?? ''),
  ),
  GoRoute(
    path: '/ask',
    builder: (context, state) => AskScreen(question: state.uri.queryParameters['q'] ?? ''),
  ),
];

/// The AI administration pages, in the Administration branch (P08's redirect keeps users who are
/// not admins out of /admin/...).
List<RouteBase> aiAdminBranchRoutes() => [
  GoRoute(
    path: '/admin/ai',
    builder: (context, state) => const AiAdminScreen(),
    routes: [GoRoute(path: 'setup', builder: (context, state) => const AiSetupWizard())],
  ),
  GoRoute(path: '/admin/usage', builder: (context, state) => const UsageScreen()),
  GoRoute(path: '/admin/queue', builder: (context, state) => const QueueScreen()),
  GoRoute(path: '/admin/index', builder: (context, state) => const IndexScreen()),
  GoRoute(path: '/admin/taxonomy', builder: (context, state) => const TaxonomyScreen()),
];
