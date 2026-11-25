// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../l10n/sfm_localizations.dart';

/// A branch of the shell: its index among StatefulShellRoute's branches and how it shows.
class ShellBranch {
  const ShellBranch(this.index, this.icon, this.selectedIcon, this.label);

  final int index;
  final IconData icon;
  final IconData selectedIcon;
  final String Function(SfmLocalizations) label;

  SfmDestination destination(SfmLocalizations l10n) =>
      SfmDestination(icon: icon, selectedIcon: selectedIcon, label: label(l10n));
}

final shellBranches = <ShellBranch>[
  ShellBranch(0, Icons.home_outlined, Icons.home, (l) => l.navHome),
  ShellBranch(1, Icons.folder_outlined, Icons.folder, (l) => l.navFiles),
  ShellBranch(2, Icons.star_outline, Icons.star, (l) => l.navFavorites),
  ShellBranch(3, Icons.delete_outline, Icons.delete, (l) => l.navTrash),
  ShellBranch(4, Icons.swap_vert, Icons.swap_vert, (l) => l.navTransfers),
  ShellBranch(5, Icons.settings_outlined, Icons.settings, (l) => l.navSettings),
  ShellBranch(
    6,
    Icons.admin_panel_settings_outlined,
    Icons.admin_panel_settings,
    (l) => l.navAdmin,
  ),
];

/// Below 600 px: Home, Files, Transfers and Settings (Favorites and Trash are in the Files menu,
/// Admin in Settings); from 600 px on, all of them, Admin for admins only.
List<ShellBranch> visibleBranches({required bool compact, required bool admin}) => [
  for (final b in shellBranches)
    if (compact ? const {0, 1, 4, 5}.contains(b.index) : (b.index != 6 || admin)) b,
];

/// The destination to highlight for the current branch: Files for Favorites and Trash, and
/// Settings for Admin, when those have no place of their own.
int highlightFor(int currentBranch, List<ShellBranch> visible) {
  final at = visible.indexWhere((b) => b.index == currentBranch);
  if (at >= 0) {
    return at;
  }
  final stand = currentBranch == 6 ? 5 : 1;
  return visible.indexWhere((b) => b.index == stand);
}

/// The palette's commands: the visible destinations and "Sign out".
List<SfmCommand> shellCommands({
  required SfmLocalizations l10n,
  required List<ShellBranch> visible,
  required void Function(int branch) go,
  required VoidCallback signOut,
}) => [
  for (final b in visible)
    SfmCommand(
      id: 'branch.${b.index}',
      label: b.label(l10n),
      icon: b.icon,
      onSelected: () => go(b.index),
    ),
  SfmCommand(id: 'signOut', label: l10n.actionSignOut, icon: Icons.logout, onSelected: signOut),
];
