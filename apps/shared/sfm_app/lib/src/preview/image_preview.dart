// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/sfm_core.dart';

/// The image from its signed URL, zoomable up to 8×.
class ImagePreview extends StatelessWidget {
  const ImagePreview({super.key, required this.file});

  final SfmFile file;

  @override
  Widget build(BuildContext context) => InteractiveViewer(
    maxScale: 8,
    child: Center(
      child: Image.network(
        file.contentUrl.toString(),
        fit: BoxFit.contain,
        errorBuilder: (context, error, stackTrace) => Icon(
          Icons.broken_image_outlined,
          size: 64,
          color: Theme.of(context).colorScheme.onSurfaceVariant,
        ),
      ),
    ),
  );
}
