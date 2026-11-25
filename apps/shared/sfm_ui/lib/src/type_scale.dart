// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';

/// One step above the Material 3 scale for reading comfort; weights 600 for titles and labels.
/// No family of its own: each system uses its font (no font ships in the package).
abstract final class SfmTypeScale {
  static TextTheme of(ColorScheme scheme) {
    TextStyle style(double size, double lineHeight, FontWeight weight) => TextStyle(
      fontSize: size,
      height: lineHeight / size,
      fontWeight: weight,
      color: scheme.onSurface,
      letterSpacing: 0,
    );

    const regular = FontWeight.w400;
    const strong = FontWeight.w600;
    return TextTheme(
      displayLarge: style(57, 64, regular),
      displayMedium: style(45, 52, regular),
      displaySmall: style(36, 44, regular),
      headlineLarge: style(32, 40, strong),
      headlineMedium: style(28, 36, strong),
      headlineSmall: style(24, 32, strong),
      titleLarge: style(22, 28, strong),
      titleMedium: style(18, 24, strong),
      titleSmall: style(15, 20, strong),
      bodyLarge: style(17, 26, regular),
      bodyMedium: style(15, 22, regular),
      bodySmall: style(13, 18, regular),
      labelLarge: style(15, 20, strong),
      labelMedium: style(13, 18, strong),
      labelSmall: style(12, 16, strong),
    );
  }
}
