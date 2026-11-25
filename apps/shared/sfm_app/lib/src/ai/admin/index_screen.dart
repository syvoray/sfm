// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/sfm_api.dart' show SfmApiException;
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../l10n/sfm_localizations.dart';
import '../../screens/error_messages.dart';
import '../../widgets/system_back.dart';
import '../admin_sections_bar.dart';
import '../labels.dart';
import 'confirm_dialogs.dart';

final _indexProvider = FutureProvider.autoDispose<SfmIndexStatus>(
  (ref) => ref.watch(aiAdminRepositoryProvider).indexStatus(),
);

/// State, coverage, the reindex reason, the targets and Reindex (Key('index.reindex')) behind
/// the estimate; index.progress events move the coverage.
class IndexScreen extends ConsumerStatefulWidget {
  const IndexScreen({super.key});

  @override
  ConsumerState<IndexScreen> createState() => _IndexScreenState();
}

class _IndexScreenState extends ConsumerState<IndexScreen> {
  String _quantization = 'scalar';

  /// What the latest index.progress said, over the status read.
  SfmIndexState? _liveState;
  double? _liveCoverage;

  Future<void> _reindex(SfmIndexStatus status) async {
    final l10n = SfmLocalizations.of(context);
    final messenger = ScaffoldMessenger.of(context);
    final estimate = status.estimate;
    final go = await confirmEstimate(
      context,
      calls: estimate.calls,
      units: estimate.tokens.toDouble(),
      unit: SfmAiUnit.tokens,
    );
    if (!go || !mounted) {
      return;
    }
    try {
      await ref.read(aiAdminRepositoryProvider).reindex(quantization: _quantization);
      messenger.showSnackBar(SnackBar(content: Text(l10n.indexReindexStarted)));
    } on SfmApiException catch (e) {
      messenger.showSnackBar(
        SnackBar(
          content: Text(
            e.code == 'reindex_running' ? l10n.indexReindexRunning : messageForError(l10n, e),
          ),
        ),
      );
    } finally {
      if (mounted) {
        setState(() {
          _liveState = null;
          _liveCoverage = null;
        });
        ref.invalidate(_indexProvider);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    ref.listen(eventStreamProvider, (_, next) {
      if (next case AsyncData(:final value) when value.type == 'index.progress') {
        final state = SfmIndexState.values.asNameMap()[value.data['state']];
        final coverage = value.data['coverage'];
        setState(() {
          _liveState = state ?? _liveState;
          if (coverage is num) {
            _liveCoverage = coverage.toDouble();
          }
        });
        if (state == SfmIndexState.ready) {
          ref.invalidate(_indexProvider);
        }
      }
    });
    final l10n = SfmLocalizations.of(context);
    final theme = Theme.of(context);
    final locale = Localizations.localeOf(context).toLanguageTag();
    final index = ref.watch(_indexProvider);
    final status = index.value;
    final state = _liveState ?? status?.state;
    final coverage = _liveCoverage ?? status?.coverage ?? 0;
    // The reasons of the contract; one this app does not know draws nothing.
    final required = switch (status?.reindexRequired) {
      'embed_model_changed' => l10n.indexRequiredModel,
      'canary_mismatch' => l10n.indexRequiredCanary,
      'collections_missing' => l10n.indexRequiredCollections,
      _ => null,
    };
    return SystemBack(
      onBack: () => context.go('/home'),
      child: Scaffold(
        appBar: AppBar(title: Text(l10n.adminSectionIndex)),
        body: ListView(
          padding: const EdgeInsets.only(bottom: SfmTokens.space8),
          children: [
            const AdminSectionsBar(current: '/admin/index'),
            if (index case AsyncError(:final error) when status == null)
              SfmErrorView(
                title: messageForError(l10n, error),
                retryLabel: l10n.actionRetry,
                onRetry: () => ref.invalidate(_indexProvider),
              ),
            if (status != null)
              Padding(
                padding: const EdgeInsets.all(SfmTokens.space4),
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.stretch,
                  spacing: SfmTokens.space3,
                  children: [
                    Align(
                      alignment: AlignmentDirectional.centerStart,
                      child: SfmStatusBadge(
                        key: const Key('index.state'),
                        label: switch (state!) {
                          SfmIndexState.ready => l10n.indexStateReady,
                          SfmIndexState.reindexing => l10n.indexStateReindexing,
                          SfmIndexState.backfilling => l10n.indexStateBackfilling,
                          SfmIndexState.unavailable => l10n.indexStateUnavailable,
                        },
                        tone: switch (state) {
                          SfmIndexState.ready => SfmTone.success,
                          SfmIndexState.unavailable => SfmTone.danger,
                          _ => SfmTone.info,
                        },
                      ),
                    ),
                    Text(l10n.indexCoverage(formatPercent(coverage, locale))),
                    LinearProgressIndicator(
                      key: const Key('index.coverage'),
                      value: coverage.clamp(0.0, 1.0),
                    ),
                    if (required != null)
                      SfmBanner(
                        message: required,
                        tone: SfmTone.warning,
                        icon: Icons.build_outlined,
                      ),
                    for (final target in status.targets)
                      ListTile(
                        key: Key('index.target.${target.id}'),
                        contentPadding: EdgeInsets.zero,
                        title: Text(
                          l10n.indexTargetLine(
                            switch (target.state) {
                              'active' => l10n.indexTargetActive,
                              'building' => l10n.indexTargetBuilding,
                              'retiring' => l10n.indexTargetRetiring,
                              final other => other,
                            },
                            target.embedModel ?? l10n.indexTargetSparse,
                            target.dimension,
                            target.quantization,
                          ),
                        ),
                        subtitle: Text(
                          l10n.indexTargetPoints(
                            target.densePoints,
                            target.points,
                            target.cursorLag,
                          ),
                        ),
                      ),
                    Text(l10n.indexQuantization, style: theme.textTheme.titleSmall),
                    // Chips and not segments: on a phone three segments split these labels
                    // inside their words.
                    Wrap(
                      key: const Key('index.quantization'),
                      spacing: SfmTokens.space2,
                      runSpacing: SfmTokens.space2,
                      children: [
                        for (final (value, label) in [
                          ('scalar', l10n.quantizationScalar),
                          ('binary', l10n.quantizationBinary),
                          ('none', l10n.quantizationNone),
                        ])
                          ChoiceChip(
                            label: Text(label),
                            selected: _quantization == value,
                            onSelected: (_) => setState(() => _quantization = value),
                          ),
                      ],
                    ),
                    Text(l10n.indexReindexBody),
                    Align(
                      alignment: AlignmentDirectional.centerStart,
                      child: FilledButton.icon(
                        key: const Key('index.reindex'),
                        onPressed: state == SfmIndexState.reindexing
                            ? null
                            : () => unawaited(_reindex(status)),
                        icon: const Icon(Icons.refresh),
                        label: Text(l10n.indexReindex),
                      ),
                    ),
                  ],
                ),
              ),
          ],
        ),
      ),
    );
  }
}
