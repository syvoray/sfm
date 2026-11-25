// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';

import '../tokens.dart';

/// A square picture of a file: its image when there is one, its icon while the image loads,
/// when it fails, and when there is none.
class SfmThumbnail extends StatelessWidget {
  const SfmThumbnail({
    super.key,
    this.image,
    required this.icon,
    this.size = 48,
    this.semanticLabel,
  });

  final ImageProvider? image;
  final IconData icon;
  final double size;
  final String? semanticLabel;

  @override
  Widget build(BuildContext context) {
    final scheme = Theme.of(context).colorScheme;
    final fallback = ColoredBox(
      color: scheme.surfaceContainerHighest,
      child: Center(
        child: Icon(icon, size: size * 0.5, color: scheme.onSurfaceVariant),
      ),
    );
    final picture = image;
    return Semantics(
      label: semanticLabel,
      image: true,
      child: ClipRRect(
        borderRadius: BorderRadius.circular(SfmTokens.radiusMedium),
        child: SizedBox.square(
          dimension: size,
          child: picture == null
              ? fallback
              : Image(
                  image: picture,
                  width: size,
                  height: size,
                  fit: BoxFit.cover,
                  excludeFromSemantics: true,
                  frameBuilder: (context, child, frame, synchronous) =>
                      frame == null && !synchronous ? fallback : child,
                  errorBuilder: (context, error, stackTrace) => fallback,
                ),
        ),
      ),
    );
  }
}
