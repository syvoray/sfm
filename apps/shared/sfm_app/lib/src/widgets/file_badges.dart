// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../l10n/sfm_localizations.dart';

/// processing: an hourglass badge (a still icon: a spinner in a list never lets pumpAndSettle
/// finish); partial: a warning badge; ready, unknown or none: nothing. P09 replaces it in
/// fileBadgeBuildersProvider with its richer pipeline badge.
Widget? pipelineBadge(BuildContext context, SfmFile file) {
  final l10n = SfmLocalizations.of(context);
  return switch (file.pipeline?.status) {
    SfmPipelineStatus.processing => SfmStatusBadge(
      label: l10n.pipelineProcessing,
      icon: Icons.hourglass_top,
      tone: SfmTone.info,
    ),
    SfmPipelineStatus.partial => SfmStatusBadge(
      label: l10n.pipelinePartial,
      icon: Icons.warning_amber,
      tone: SfmTone.warning,
    ),
    _ => null,
  };
}
