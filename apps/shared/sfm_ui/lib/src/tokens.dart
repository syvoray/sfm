// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter/foundation.dart';
import 'package:material_ui/material_ui.dart';

/// The colors Material's scheme does not have (success, warning and the AI's violet) and the
/// measures of the SFM look. A proposal, for the owner to react to: changing the identity is
/// changing the values here and making the reference images again.
@immutable
class SfmTokens extends ThemeExtension<SfmTokens> {
  const SfmTokens({
    required this.success,
    required this.onSuccess,
    required this.successContainer,
    required this.onSuccessContainer,
    required this.warning,
    required this.onWarning,
    required this.warningContainer,
    required this.onWarningContainer,
    required this.ai,
    required this.onAi,
    required this.aiContainer,
    required this.onAiContainer,
  });

  final Color success, onSuccess, successContainer, onSuccessContainer;
  final Color warning, onWarning, warningContainer, onWarningContainer;
  final Color ai, onAi, aiContainer, onAiContainer;

  static const SfmTokens light = SfmTokens(
    success: Color(0xFF1E7B4E),
    onSuccess: Color(0xFFFFFFFF),
    successContainer: Color(0xFFC8F0D9),
    onSuccessContainer: Color(0xFF00391F),
    warning: Color(0xFF8A5100),
    onWarning: Color(0xFFFFFFFF),
    warningContainer: Color(0xFFFFDDB4),
    onWarningContainer: Color(0xFF2C1600),
    ai: Color(0xFF6A3DE8),
    onAi: Color(0xFFFFFFFF),
    aiContainer: Color(0xFFE8DDFF),
    onAiContainer: Color(0xFF22005D),
  );

  static const SfmTokens dark = SfmTokens(
    success: Color(0xFF7FD8A6),
    onSuccess: Color(0xFF00391F),
    successContainer: Color(0xFF005231),
    onSuccessContainer: Color(0xFFC8F0D9),
    warning: Color(0xFFFFB95C),
    onWarning: Color(0xFF4A2800),
    warningContainer: Color(0xFF6A3C00),
    onWarningContainer: Color(0xFFFFDDB4),
    ai: Color(0xFFCDBDFF),
    onAi: Color(0xFF3B0E9C),
    aiContainer: Color(0xFF5225C9),
    onAiContainer: Color(0xFFE8DDFF),
  );

  // Spacing, in multiples of 4.
  static const double space1 = 4,
      space2 = 8,
      space3 = 12,
      space4 = 16,
      space5 = 20,
      space6 = 24,
      space8 = 32,
      space10 = 40,
      space12 = 48,
      space16 = 64;

  // Wide corners.
  static const double radiusSmall = 8,
      radiusMedium = 12,
      radiusLarge = 16,
      radiusExtraLarge = 24,
      radiusDialog = 28;

  // Discreet motion.
  static const Duration motionShort = Duration(milliseconds: 120);
  static const Duration motionMedium = Duration(milliseconds: 220);
  static const Duration motionLong = Duration(milliseconds: 320);
  static const Curve motionCurve = Curves.easeOutCubic;

  /// The tokens of the context's theme; the light or dark ones for a theme made without them.
  static SfmTokens of(BuildContext context) {
    final theme = Theme.of(context);
    return theme.extension<SfmTokens>() ?? (theme.brightness == Brightness.dark ? dark : light);
  }

  List<Color> get _colors => [
    success,
    onSuccess,
    successContainer,
    onSuccessContainer,
    warning,
    onWarning,
    warningContainer,
    onWarningContainer,
    ai,
    onAi,
    aiContainer,
    onAiContainer,
  ];

  static SfmTokens _fromColors(List<Color> c) => SfmTokens(
    success: c[0],
    onSuccess: c[1],
    successContainer: c[2],
    onSuccessContainer: c[3],
    warning: c[4],
    onWarning: c[5],
    warningContainer: c[6],
    onWarningContainer: c[7],
    ai: c[8],
    onAi: c[9],
    aiContainer: c[10],
    onAiContainer: c[11],
  );

  @override
  SfmTokens copyWith({
    Color? success,
    Color? onSuccess,
    Color? successContainer,
    Color? onSuccessContainer,
    Color? warning,
    Color? onWarning,
    Color? warningContainer,
    Color? onWarningContainer,
    Color? ai,
    Color? onAi,
    Color? aiContainer,
    Color? onAiContainer,
  }) => SfmTokens(
    success: success ?? this.success,
    onSuccess: onSuccess ?? this.onSuccess,
    successContainer: successContainer ?? this.successContainer,
    onSuccessContainer: onSuccessContainer ?? this.onSuccessContainer,
    warning: warning ?? this.warning,
    onWarning: onWarning ?? this.onWarning,
    warningContainer: warningContainer ?? this.warningContainer,
    onWarningContainer: onWarningContainer ?? this.onWarningContainer,
    ai: ai ?? this.ai,
    onAi: onAi ?? this.onAi,
    aiContainer: aiContainer ?? this.aiContainer,
    onAiContainer: onAiContainer ?? this.onAiContainer,
  );

  /// Color.lerp field by field.
  @override
  SfmTokens lerp(SfmTokens? other, double t) {
    if (other == null) {
      return this;
    }
    final to = other._colors;
    final from = _colors;
    return _fromColors([for (var i = 0; i < from.length; i++) Color.lerp(from[i], to[i], t)!]);
  }

  @override
  bool operator ==(Object other) => other is SfmTokens && listEquals(other._colors, _colors);

  @override
  int get hashCode => Object.hashAll(_colors);
}
