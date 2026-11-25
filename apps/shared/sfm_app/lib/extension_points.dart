// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// Where P09 plugs into the screens of P08 (contract §6.2).
library;

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/sfm_core.dart';

import 'src/ai/extensions.dart';
import 'src/l10n/sfm_localizations.dart';
import 'src/screens/file/tabs.dart';
import 'src/shell/status_area.dart';

class FileDetailTab {
  const FileDetailTab({required this.id, required this.label, required this.builder});
  final String id; // 'preview', 'details', 'versions' (P08); 'insights', 'notes' (P09)
  final String Function(BuildContext) label;
  final Widget Function(BuildContext, SfmFile) builder;
}

final fileDetailTabsProvider = Provider<List<FileDetailTab>>(
  (ref) => [
    FileDetailTab(
      id: 'preview',
      label: (context) => SfmLocalizations.of(context).fileTabPreview,
      builder: (context, file) => PreviewTab(file: file),
    ),
    ...aiFileDetailTabs(ref),
    FileDetailTab(
      id: 'details',
      label: (context) => SfmLocalizations.of(context).fileTabDetails,
      builder: (context, file) => DetailsTab(file: file),
    ),
    FileDetailTab(
      id: 'versions',
      label: (context) => SfmLocalizations.of(context).fileTabVersions,
      builder: (context, file) => VersionsTab(file: file),
    ),
  ],
);

/// Small widgets shown on a file tile or row: category, notes and pipeline state (P09).
final fileBadgeBuildersProvider = Provider<List<Widget? Function(BuildContext, SfmFile)>>(
  aiFileBadges,
);

/// Widgets shown in the shell's status area: not encrypted, offline, and the AI origin (P09).
final shellStatusBuildersProvider = Provider<List<WidgetBuilder>>(
  (ref) => [
    (context) => const InsecureIndicator(),
    (context) => const OfflineIndicator(),
    ...aiShellStatus(ref),
  ],
);

class AdminSection {
  const AdminSection({required this.route, required this.label, required this.icon});
  final String route;
  final String Function(BuildContext) label;
  final IconData icon;
}

final adminSectionsProvider = Provider<List<AdminSection>>(
  (ref) => [
    AdminSection(
      route: '/admin/users',
      label: (context) => SfmLocalizations.of(context).adminUsersTitle,
      icon: Icons.group_outlined,
    ),
    ...aiAdminSections(ref),
  ],
);

/// What the home search field does on submit: /search with the server's search feature (P09),
/// otherwise a screen saying search needs it (P08).
final searchSubmitHandlerProvider = Provider<void Function(BuildContext, String query)>(
  aiSearchSubmitHandler,
);
