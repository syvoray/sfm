// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';

import 'tone.dart';

/// A pill with a label, an optional icon, and a delete button when onDeleted is given. avatar,
/// when given, is drawn in place of the icon (an icon with a badge, for one).
class SfmChip extends StatelessWidget {
  const SfmChip({
    super.key,
    required this.label,
    this.icon,
    this.avatar,
    this.tone = SfmTone.neutral,
    this.selected = false,
    this.onPressed,
    this.onDeleted,
    this.deleteTooltip,
  });

  final String label;
  final IconData? icon;
  final Widget? avatar;
  final SfmTone tone;
  final bool selected;
  final VoidCallback? onPressed;
  final VoidCallback? onDeleted;
  final String? deleteTooltip;

  @override
  Widget build(BuildContext context) {
    final (background, foreground) = toneColors(context, tone);
    final scheme = Theme.of(context).colorScheme;
    return RawChip(
      label: Text(label),
      labelStyle: Theme.of(context).textTheme.labelLarge?.copyWith(color: foreground),
      avatar: avatar ?? (icon == null ? null : Icon(icon, size: 18, color: foreground)),
      backgroundColor: background,
      selectedColor: background,
      selected: selected,
      showCheckmark: false,
      side: selected ? BorderSide(color: scheme.primary, width: 2) : BorderSide.none,
      shape: const StadiumBorder(),
      onPressed: onPressed,
      onDeleted: onDeleted,
      deleteIconColor: foreground,
      deleteButtonTooltipMessage: deleteTooltip,
    );
  }
}
