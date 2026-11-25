// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';

import '../tokens.dart';
import 'tone.dart';

/// A small numbered chip in the ai tone (`Key('sfm.citation.<number>')`).
class SfmCitationChip extends StatelessWidget {
  const SfmCitationChip({super.key, required this.number, required this.tooltip, this.onPressed});

  final int number;
  final String tooltip;
  final VoidCallback? onPressed;

  @override
  Widget build(BuildContext context) {
    final (background, foreground) = toneColors(context, SfmTone.ai);
    final style = Theme.of(context).textTheme.labelSmall
        ?.copyWith(color: foreground, fontWeight: FontWeight.w600, height: 1);
    return Tooltip(
      key: Key('sfm.citation.$number'),
      message: tooltip,
      child: Material(
        color: background,
        shape: const StadiumBorder(),
        clipBehavior: Clip.antiAlias,
        child: InkWell(
          onTap: onPressed,
          child: ConstrainedBox(
            constraints: const BoxConstraints(minWidth: 20, minHeight: 20),
            child: Padding(
              padding: const EdgeInsets.symmetric(horizontal: SfmTokens.space1 + 2),
              child: Center(widthFactor: 1, heightFactor: 1, child: Text('$number', style: style)),
            ),
          ),
        ),
      ),
    );
  }
}
