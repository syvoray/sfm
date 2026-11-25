// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';

import '../tokens.dart';

/// Grid cell. Selected: a check badge and the primary container color; semantics selected.
class SfmFileTile extends StatelessWidget {
  const SfmFileTile({
    super.key,
    required this.title,
    this.subtitle,
    required this.thumbnail,
    this.badges = const [],
    this.selected = false,
    this.onTap,
    this.onLongPress,
    this.onSecondaryTapDown,
  });

  final String title;
  final String? subtitle;
  final Widget thumbnail;
  final List<Widget> badges;
  final bool selected;
  final VoidCallback? onTap;
  final VoidCallback? onLongPress;

  /// Right click: context menu at the pointer.
  final void Function(TapDownDetails details)? onSecondaryTapDown;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    return Semantics(
      selected: selected,
      button: onTap != null,
      child: Material(
        color: selected ? scheme.primaryContainer : scheme.surfaceContainerLow,
        borderRadius: BorderRadius.circular(SfmTokens.radiusLarge),
        clipBehavior: Clip.antiAlias,
        child: InkWell(
          onTap: onTap,
          onLongPress: onLongPress,
          onSecondaryTapDown: onSecondaryTapDown,
          child: Stack(
            children: [
              Padding(
                padding: const EdgeInsets.all(SfmTokens.space3),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    Expanded(child: Center(child: thumbnail)),
                    const SizedBox(height: SfmTokens.space2),
                    Text(
                      title,
                      maxLines: 2,
                      overflow: TextOverflow.ellipsis,
                      style: theme.textTheme.titleSmall,
                    ),
                    if (subtitle != null)
                      Text(
                        subtitle!,
                        maxLines: 1,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.bodySmall?.copyWith(color: scheme.onSurfaceVariant),
                      ),
                    if (badges.isNotEmpty) ...[
                      const SizedBox(height: SfmTokens.space1),
                      Wrap(
                        spacing: SfmTokens.space1,
                        runSpacing: SfmTokens.space1,
                        children: badges,
                      ),
                    ],
                  ],
                ),
              ),
              if (selected)
                Positioned(
                  top: SfmTokens.space2,
                  right: SfmTokens.space2,
                  child: Icon(Icons.check_circle, color: scheme.primary),
                ),
            ],
          ),
        ),
      ),
    );
  }
}
