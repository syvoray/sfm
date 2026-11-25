// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';
import 'package:sfm_ui/sfm_ui.dart';

/// A titled group of the settings screen.
class SettingsSection extends StatelessWidget {
  const SettingsSection({super.key, required this.title, required this.children});

  final String title;
  final List<Widget> children;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Padding(
      padding: const EdgeInsets.only(top: SfmTokens.space4),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Padding(
            padding: const EdgeInsets.symmetric(
              horizontal: SfmTokens.space4,
              vertical: SfmTokens.space2,
            ),
            child: Text(
              title,
              style: theme.textTheme.titleSmall?.copyWith(color: theme.colorScheme.primary),
            ),
          ),
          ...children,
        ],
      ),
    );
  }
}

/// Padding for a control that is not a list tile.
class SettingsControl extends StatelessWidget {
  const SettingsControl({super.key, required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.symmetric(horizontal: SfmTokens.space4, vertical: SfmTokens.space2),
    child: child,
  );
}
