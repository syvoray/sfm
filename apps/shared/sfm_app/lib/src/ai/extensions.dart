// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// What P09 adds to P08's extension points (contract §6.2), by server feature.
library;

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';

import '../../extension_points.dart';
import '../l10n/sfm_localizations.dart';
import '../notes/notes_tab.dart';
import '../shell/search_unavailable.dart';
import 'ai_origin_indicator.dart';
import 'file_badges.dart';
import 'insights_tab.dart';

bool hasFeature(Ref ref, String feature) =>
    ref.watch(serverInfoProvider).value?.features.contains(feature) ?? false;

/// Insights and notes, with "ingestion".
List<FileDetailTab> aiFileDetailTabs(Ref ref) => [
  if (hasFeature(ref, 'ingestion')) ...[
    FileDetailTab(
      id: 'insights',
      label: (context) => SfmLocalizations.of(context).fileTabInsights,
      builder: (context, file) => InsightsTab(file: file),
    ),
    FileDetailTab(
      id: 'notes',
      label: (context) => SfmLocalizations.of(context).fileTabNotes,
      builder: (context, file) => NotesTab(file: file),
    ),
  ],
];

/// Replaces P08's pipelineBadge: categoryBadge and notesCountBadge with "ingestion", then
/// aiPipelineBadge always.
List<Widget? Function(BuildContext, SfmFile)> aiFileBadges(Ref ref) => [
  if (hasFeature(ref, 'ingestion')) ...[categoryBadge, notesCountBadge],
  aiPipelineBadge,
];

/// The AI origin indicator, with "ai".
List<WidgetBuilder> aiShellStatus(Ref ref) => [
  if (hasFeature(ref, 'ai')) (context) => const AiOriginIndicator(),
];

/// /admin/ai and /admin/usage with "ai"; /admin/queue always; /admin/index with "search";
/// /admin/taxonomy with "ingestion".
List<AdminSection> aiAdminSections(Ref ref) => [
  if (hasFeature(ref, 'ai')) ...[
    AdminSection(
      route: '/admin/ai',
      label: (context) => SfmLocalizations.of(context).adminSectionAi,
      icon: Icons.auto_awesome_outlined,
    ),
    AdminSection(
      route: '/admin/usage',
      label: (context) => SfmLocalizations.of(context).adminSectionUsage,
      icon: Icons.bar_chart_outlined,
    ),
  ],
  AdminSection(
    route: '/admin/queue',
    label: (context) => SfmLocalizations.of(context).adminSectionQueue,
    icon: Icons.pending_actions_outlined,
  ),
  if (hasFeature(ref, 'search'))
    AdminSection(
      route: '/admin/index',
      label: (context) => SfmLocalizations.of(context).adminSectionIndex,
      icon: Icons.manage_search_outlined,
    ),
  if (hasFeature(ref, 'ingestion'))
    AdminSection(
      route: '/admin/taxonomy',
      label: (context) => SfmLocalizations.of(context).adminSectionTaxonomy,
      icon: Icons.category_outlined,
    ),
];

/// Opens `/search?q=<query>` with "search"; otherwise P08's SearchUnavailableDialog.
void Function(BuildContext, String) aiSearchSubmitHandler(Ref ref) => hasFeature(ref, 'search')
    ? (context, query) => context.go(Uri(path: '/search', queryParameters: {'q': query}).toString())
    : (context, query) => showSearchUnavailable(context);
