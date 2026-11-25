// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';

import '../tokens.dart';

/// List row with the same states as SfmFileTile and an optional trailing (size, date, menu).
class SfmFileRow extends StatelessWidget {
  const SfmFileRow({
    super.key,
    required this.title,
    this.subtitle,
    required this.leading,
    this.badges = const [],
    this.trailing,
    this.selected = false,
    this.onTap,
    this.onLongPress,
    this.onSecondaryTapDown,
  });

  final String title;
  final String? subtitle;
  final Widget leading;
  final List<Widget> badges;
  final Widget? trailing;
  final bool selected;
  final VoidCallback? onTap;
  final VoidCallback? onLongPress;
  final void Function(TapDownDetails details)? onSecondaryTapDown;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Semantics(
      selected: selected,
      button: onTap != null,
      child: Material(
        color: selected ? scheme.primaryContainer : Colors.transparent,
        borderRadius: BorderRadius.circular(SfmTokens.radiusMedium),
        clipBehavior: Clip.antiAlias,
        child: InkWell(
          onTap: onTap,
          onLongPress: onLongPress,
          onSecondaryTapDown: onSecondaryTapDown,
          child: Padding(
            padding: const EdgeInsets.symmetric(
              horizontal: SfmTokens.space3,
              vertical: SfmTokens.space2,
            ),
            child: Row(
              children: [
                if (selected) Icon(Icons.check_circle, color: scheme.primary) else leading,
                const SizedBox(width: SfmTokens.space3),
                Expanded(
                  child: Column(
                    crossAxisAlignment: CrossAxisAlignment.start,
                    mainAxisSize: MainAxisSize.min,
                    children: [
                      Text(
                        title,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.bodyLarge,
                      ),
                      if (subtitle != null || badges.isNotEmpty)
                        Wrap(
                          spacing: SfmTokens.space2,
                          crossAxisAlignment: WrapCrossAlignment.center,
                          children: [
                            if (subtitle != null)
                              Text(
                                subtitle!,
                                style: theme.textTheme.bodySmall?.copyWith(
                                  color: scheme.onSurfaceVariant,
                                ),
                              ),
                            ...badges,
                          ],
                        ),
                    ],
                  ),
                ),
                if (trailing != null) ...[const SizedBox(width: SfmTokens.space2), trailing!],
              ],
            ),
          ),
        ),
      ),
    );
  }
}
