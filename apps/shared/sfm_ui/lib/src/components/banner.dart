// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';

import '../tokens.dart';
import 'tone.dart';

/// A message across the content, colored by its tone, with optional actions: beside the message,
/// or under it on a narrow screen, where they would leave the message a column a few letters wide.
class SfmBanner extends StatelessWidget {
  const SfmBanner({
    super.key,
    required this.message,
    this.tone = SfmTone.info,
    this.icon,
    this.actions = const [],
  });

  final String message;
  final SfmTone tone;
  final IconData? icon;
  final List<Widget> actions;

  /// Below this screen width the actions go under the message.
  static const double actionsBelowWidth = 480;

  @override
  Widget build(BuildContext context) {
    final (background, foreground) = toneColors(context, tone);
    final lead = [
      if (icon != null) ...[Icon(icon, color: foreground), const SizedBox(width: SfmTokens.space3)],
      Expanded(
        child: Text(
          message,
          style: Theme.of(context).textTheme.bodyMedium?.copyWith(color: foreground),
        ),
      ),
    ];
    return Material(
      color: background,
      borderRadius: BorderRadius.circular(SfmTokens.radiusLarge),
      child: Padding(
        padding: const EdgeInsets.symmetric(
          horizontal: SfmTokens.space4,
          vertical: SfmTokens.space3,
        ),
        // The screen's width and not a LayoutBuilder: dialogs measure their content first.
        child: actions.isEmpty || MediaQuery.sizeOf(context).width >= actionsBelowWidth
            ? Row(children: [...lead, ...actions])
            : Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                children: [
                  Row(children: lead),
                  OverflowBar(
                    alignment: MainAxisAlignment.end,
                    spacing: SfmTokens.space2,
                    children: actions,
                  ),
                ],
              ),
      ),
    );
  }
}
