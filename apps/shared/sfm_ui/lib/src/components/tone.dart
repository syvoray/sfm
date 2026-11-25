// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';

import '../tokens.dart';

enum SfmTone { neutral, info, success, warning, danger, ai }

/// Background and foreground of a tone: surfaceContainerHighest/onSurfaceVariant,
/// primaryContainer/onPrimaryContainer, the success, warning and ai containers of SfmTokens, and
/// errorContainer/onErrorContainer.
(Color background, Color foreground) toneColors(BuildContext context, SfmTone tone) {
  final scheme = Theme.of(context).colorScheme;
  final tokens = SfmTokens.of(context);
  return switch (tone) {
    SfmTone.neutral => (scheme.surfaceContainerHighest, scheme.onSurfaceVariant),
    SfmTone.info => (scheme.primaryContainer, scheme.onPrimaryContainer),
    SfmTone.success => (tokens.successContainer, tokens.onSuccessContainer),
    SfmTone.warning => (tokens.warningContainer, tokens.onWarningContainer),
    SfmTone.danger => (scheme.errorContainer, scheme.onErrorContainer),
    SfmTone.ai => (tokens.aiContainer, tokens.onAiContainer),
  };
}
