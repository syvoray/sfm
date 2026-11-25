// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';

/// Gives widgets from packages that still use package:flutter/material.dart (flutter_markdown_plus,
/// video_player) the old Theme and MaterialLocalizations, mapped from ours by
/// MaterialUiCompatibilityBridge. The only place in the app with `// ignore:
/// deprecated_member_use`.
class LegacyMaterialScope extends StatelessWidget {
  const LegacyMaterialScope({super.key, required this.child});

  final Widget child;

  @override
  Widget build(BuildContext context) =>
      // flutter_markdown_plus 1.0.12 and video_player 2.14.1 still use
      // package:flutter/material.dart; remove this scope when they move to material_ui.
      // ignore: deprecated_member_use
      MaterialUiCompatibilityBridge(child: child);
}
