// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../l10n/sfm_localizations.dart';
import 'labels.dart';

/// The file's category in the taxonomy's words; null without a category.
Widget? categoryBadge(BuildContext context, SfmFile file) {
  final category = file.category;
  return category == null ? null : CategoryBadge(category: category);
}

/// "2 notes" (File.notes_count, contract §4.14); null without notes.
Widget? notesCountBadge(BuildContext context, SfmFile file) => file.notesCount > 0
    ? SfmStatusBadge(
        label: SfmLocalizations.of(context).notesCount(file.notesCount),
        icon: Icons.sticky_note_2_outlined,
      )
    : null;

/// The analysis state; null when the file's pipeline is absent or ready.
Widget? aiPipelineBadge(BuildContext context, SfmFile file) {
  final summary = summarizePipeline(file.pipeline);
  return summary == null || summary.phase == SfmPipelinePhase.ready
      ? null
      : PipelineStateBadge(file: file);
}

class CategoryBadge extends ConsumerWidget {
  const CategoryBadge({super.key, required this.category});

  final String category;

  @override
  Widget build(BuildContext context, WidgetRef ref) => SfmStatusBadge(
    label: categoryLabel(
      SfmLocalizations.of(context),
      category,
      ref.watch(taxonomyProvider).value ?? const [],
    ),
  );
}

/// The live state: latestPipeline + summarizePipeline + pipelineText; Key('pipeline.state'). With
/// showReady, "Ready" shows too (file header and insights); otherwise a ready state draws
/// nothing. Its icons stand still: nothing spins forever in a list.
class PipelineStateBadge extends ConsumerWidget {
  const PipelineStateBadge({super.key, required this.file, this.showReady = false});

  final SfmFile file;
  final bool showReady;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = SfmLocalizations.of(context);
    final summary = summarizePipeline(latestPipeline(ref.watch(pipelineStatusProvider), file));
    if (summary == null || (summary.phase == SfmPipelinePhase.ready && !showReady)) {
      return const SizedBox.shrink();
    }
    final (tone, icon) = switch (summary.phase) {
      SfmPipelinePhase.analyzing => (SfmTone.info, Icons.hourglass_top),
      SfmPipelinePhase.ready => (SfmTone.success, Icons.check),
      SfmPipelinePhase.waitingModel => (SfmTone.warning, Icons.schedule),
      SfmPipelinePhase.noModel => (SfmTone.warning, Icons.block),
      SfmPipelinePhase.waitingBudget => (SfmTone.warning, Icons.savings_outlined),
      SfmPipelinePhase.failed => (SfmTone.warning, Icons.warning_amber),
    };
    final badge = SfmStatusBadge(
      key: const Key('pipeline.state'),
      label: pipelineText(l10n, summary),
      tone: tone,
      icon: icon,
    );
    final reason = summary.reason;
    return summary.phase == SfmPipelinePhase.failed && reason != null
        ? Tooltip(message: stageReasonText(l10n, reason), child: badge)
        : badge;
  }
}
