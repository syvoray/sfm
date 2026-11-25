// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';

import 'tokens.dart';
import 'type_scale.dart';

/// The light and dark themes: Material 3 from the "Syvoray" blue, the SFM type scale, the
/// tokens, wide corners and pill-shaped indicators.
abstract final class SfmTheme {
  static const Color seed = Color(0xFF3550DC);

  static ThemeData light() => _theme(Brightness.light, SfmTokens.light);

  static ThemeData dark() => _theme(Brightness.dark, SfmTokens.dark);

  static ThemeData _theme(Brightness brightness, SfmTokens tokens) {
    final scheme = ColorScheme.fromSeed(seedColor: seed, brightness: brightness);
    return ThemeData(
      useMaterial3: true,
      colorScheme: scheme,
      textTheme: SfmTypeScale.of(scheme),
      extensions: [tokens],
      cardTheme: CardThemeData(
        elevation: 0,
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(SfmTokens.radiusLarge)),
      ),
      dialogTheme: DialogThemeData(
        shape: RoundedRectangleBorder(borderRadius: BorderRadius.circular(SfmTokens.radiusDialog)),
      ),
      inputDecorationTheme: InputDecorationThemeData(
        filled: true,
        border: OutlineInputBorder(
          borderRadius: BorderRadius.circular(SfmTokens.radiusMedium),
          borderSide: BorderSide.none,
        ),
      ),
      chipTheme: const ChipThemeData(shape: StadiumBorder()),
      navigationBarTheme: const NavigationBarThemeData(indicatorShape: StadiumBorder()),
      navigationRailTheme: const NavigationRailThemeData(indicatorShape: StadiumBorder()),
    );
  }
}
