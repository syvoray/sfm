// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../l10n/sfm_localizations.dart';
import '../../screens/error_messages.dart';
import '../../widgets/system_back.dart';
import '../admin_sections_bar.dart';
import '../labels.dart';

final _queueProvider = FutureProvider.autoDispose<SfmQueueStats>(
  (ref) => ref.watch(aiAdminRepositoryProvider).queueStats(),
);

/// A job kind in words; the kind itself when this app does not know it.
String jobKindText(SfmLocalizations l10n, String kind) => switch (kind) {
  'probe' => l10n.jobProbe,
  'import' => l10n.jobImport,
  'extract_text' => l10n.jobExtractText,
  'transcribe' => l10n.jobTranscribe,
  'describe' => l10n.jobDescribe,
  'analyze' => l10n.jobAnalyze,
  'chunk' => l10n.jobChunk,
  'note_transcribe' => l10n.jobNoteTranscribe,
  'index_backfill' => l10n.jobIndexBackfill,
  'reindex' => l10n.jobReindex,
  _ => kind,
};

/// Counts per job kind, the oldest queued job and the parked reasons in words; refreshes every
/// 5 s while shown.
class QueueScreen extends ConsumerStatefulWidget {
  const QueueScreen({super.key});

  @override
  ConsumerState<QueueScreen> createState() => _QueueScreenState();
}

class _QueueScreenState extends ConsumerState<QueueScreen> {
  Timer? _refresh;

  @override
  void initState() {
    super.initState();
    _refresh = Timer.periodic(const Duration(seconds: 5), (_) => ref.invalidate(_queueProvider));
  }

  @override
  void dispose() {
    _refresh?.cancel();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final theme = Theme.of(context);
    final queue = ref.watch(_queueProvider);
    final stats = queue.value;
    final empty =
        stats != null &&
        stats.parked.isEmpty &&
        stats.kinds.every((k) => k.queued + k.running + k.parked + k.failed + k.done == 0);
    return SystemBack(
      onBack: () => context.go('/home'),
      child: Scaffold(
        appBar: AppBar(title: Text(l10n.adminSectionQueue)),
        body: ListView(
          padding: const EdgeInsets.only(bottom: SfmTokens.space8),
          children: [
            const AdminSectionsBar(current: '/admin/queue'),
            if (queue case AsyncError(:final error) when stats == null)
              SfmErrorView(
                title: messageForError(l10n, error),
                retryLabel: l10n.actionRetry,
                onRetry: () => ref.invalidate(_queueProvider),
              ),
            if (empty)
              Padding(padding: const EdgeInsets.all(SfmTokens.space4), child: Text(l10n.queueEmpty))
            else if (stats != null) ...[
              for (final kind in stats.kinds)
                ListTile(
                  key: Key('queue.kind.${kind.kind}'),
                  title: Text(jobKindText(l10n, kind.kind)),
                  subtitle: Text(
                    l10n.queueCounts(
                      kind.queued,
                      kind.running,
                      kind.parked,
                      kind.failed,
                      kind.done,
                    ),
                  ),
                ),
              Padding(
                padding: const EdgeInsets.symmetric(horizontal: SfmTokens.space4),
                child: Text(l10n.queueOldest(formatPosition(stats.oldestQueued))),
              ),
              if (stats.parked.isNotEmpty) ...[
                Padding(
                  padding: const EdgeInsets.fromLTRB(
                    SfmTokens.space4,
                    SfmTokens.space6,
                    SfmTokens.space4,
                    SfmTokens.space2,
                  ),
                  child: Text(l10n.queueParkedTitle, style: theme.textTheme.titleMedium),
                ),
                for (final MapEntry(key: reason, value: jobs) in stats.parked.entries)
                  ListTile(
                    key: Key('queue.parked.$reason'),
                    title: Text(stageReasonText(l10n, reason)),
                    trailing: Text(l10n.queueParkedJobs(jobs)),
                  ),
              ],
            ],
          ],
        ),
      ),
    );
  }
}
