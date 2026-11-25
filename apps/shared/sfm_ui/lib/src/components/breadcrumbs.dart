// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';

class SfmCrumb {
  const SfmCrumb({required this.id, required this.label});

  final String id;
  final String label;
}

/// With more than maxVisible items: the first, a "more" button (Key('sfm.breadcrumbs.more'))
/// whose menu lists the hidden ones, and the last maxVisible - 2. Every crumb but the last can be
/// tapped and, through dropTargetBuilder, be a drop target.
class SfmBreadcrumbs extends StatelessWidget {
  const SfmBreadcrumbs({
    super.key,
    required this.items,
    required this.onSelected,
    this.maxVisible = 4,
    this.dropTargetBuilder,
  });

  final List<SfmCrumb> items;
  final ValueChanged<String> onSelected;
  final int maxVisible;
  final Widget Function(SfmCrumb crumb, Widget child)? dropTargetBuilder;

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    final collapsed = items.length > maxVisible;
    final tail = collapsed
        ? items.sublist(items.length - (maxVisible - 2))
        : items.skip(1).toList();
    final hidden = collapsed
        ? items.sublist(1, items.length - (maxVisible - 2))
        : const <SfmCrumb>[];
    Widget crumb(SfmCrumb c) {
      if (identical(c, items.last)) {
        return Padding(
          padding: const EdgeInsets.symmetric(horizontal: 8),
          child: Text(c.label, style: theme.textTheme.titleSmall, overflow: TextOverflow.ellipsis),
        );
      }
      final button = TextButton(onPressed: () => onSelected(c.id), child: Text(c.label));
      return dropTargetBuilder?.call(c, button) ?? button;
    }

    final separator = Icon(
      Icons.chevron_right,
      size: 18,
      color: theme.colorScheme.onSurfaceVariant,
    );
    return SingleChildScrollView(
      scrollDirection: Axis.horizontal,
      reverse: true, // the current folder stays in sight
      child: Row(
        children: [
          if (items.isNotEmpty) crumb(items.first),
          if (collapsed) ...[
            separator,
            PopupMenuButton<String>(
              key: const Key('sfm.breadcrumbs.more'),
              icon: const Icon(Icons.more_horiz),
              onSelected: onSelected,
              itemBuilder: (context) => [
                for (final c in hidden) PopupMenuItem(value: c.id, child: Text(c.label)),
              ],
            ),
          ],
          for (final c in tail) ...[separator, crumb(c)],
        ],
      ),
    );
  }
}
