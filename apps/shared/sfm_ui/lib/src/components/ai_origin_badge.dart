// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';

import 'chip.dart';
import 'tone.dart';

enum SfmAiOrigin { off, local, external, mixed }

/// The permanent "where the AI runs" badge (spec §9.7, §14.2): local -> success tone and
/// Icons.lan_outlined; external and mixed -> warning tone and Icons.cloud_outlined /
/// Icons.cloud_sync_outlined; off -> neutral and Icons.cloud_off_outlined. attention adds a small
/// error-colored dot on the icon (Key('sfm.aiOrigin.attention')).
class SfmAiOriginBadge extends StatelessWidget {
  const SfmAiOriginBadge({
    super.key,
    required this.origin,
    required this.label,
    this.tooltip,
    this.attention = false,
    this.onPressed,
  });

  final SfmAiOrigin origin;
  final String label;
  final String? tooltip;
  final bool attention;
  final VoidCallback? onPressed;

  @override
  Widget build(BuildContext context) {
    final (tone, icon) = switch (origin) {
      SfmAiOrigin.local => (SfmTone.success, Icons.lan_outlined),
      SfmAiOrigin.external => (SfmTone.warning, Icons.cloud_outlined),
      SfmAiOrigin.mixed => (SfmTone.warning, Icons.cloud_sync_outlined),
      SfmAiOrigin.off => (SfmTone.neutral, Icons.cloud_off_outlined),
    };
    final (_, foreground) = toneColors(context, tone);
    final chip = SfmChip(
      label: label,
      icon: icon,
      tone: tone,
      // The dot goes on the icon: around the whole chip it would float above it wherever the
      // chip keeps a 48 px touch target.
      avatar: attention
          ? Badge(
              key: const Key('sfm.aiOrigin.attention'),
              backgroundColor: Theme.of(context).colorScheme.error,
              child: Icon(icon, size: 18, color: foreground),
            )
          : null,
      onPressed: onPressed,
    );
    final tooltip = this.tooltip;
    return tooltip == null ? chip : Tooltip(message: tooltip, child: chip);
  }
}
