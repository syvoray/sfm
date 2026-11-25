// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';

import '../tokens.dart';
import 'tone.dart';

/// A small pill that says where something stands; busy shows a spinner before the label.
class SfmStatusBadge extends StatelessWidget {
  const SfmStatusBadge({
    super.key,
    required this.label,
    this.tone = SfmTone.neutral,
    this.icon,
    this.busy = false,
  });

  final String label;
  final SfmTone tone;
  final IconData? icon;
  final bool busy;

  @override
  Widget build(BuildContext context) {
    final (background, foreground) = toneColors(context, tone);
    final leading = busy
        ? SizedBox.square(
            dimension: 12,
            child: CircularProgressIndicator(strokeWidth: 2, color: foreground),
          )
        : icon == null
        ? null
        : Icon(icon, size: 14, color: foreground);
    return DecoratedBox(
      decoration: ShapeDecoration(color: background, shape: const StadiumBorder()),
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: SfmTokens.space2, vertical: 2),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            if (leading != null) ...[leading, const SizedBox(width: SfmTokens.space1)],
            Flexible(
              child: Text(
                label,
                maxLines: 1,
                overflow: TextOverflow.ellipsis,
                style: Theme.of(context).textTheme.labelSmall?.copyWith(color: foreground),
              ),
            ),
          ],
        ),
      ),
    );
  }
}
