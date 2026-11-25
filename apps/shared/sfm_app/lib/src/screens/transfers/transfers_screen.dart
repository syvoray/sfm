// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../formatting.dart';
import '../../l10n/sfm_localizations.dart';
import '../../providers.dart';
import '../../widgets/system_back.dart';
import '../error_messages.dart';

/// Why a transfer failed, in words.
String transferFailure(SfmLocalizations l10n, String? code) => switch (code) {
  'upload_stalled' || 'download_stalled' => l10n.transferStalled,
  'upload_too_large' => l10n.transferTooLarge,
  'name_conflict' => l10n.errorNameConflict,
  _ => l10n.errorGeneric,
};

/// This device's uploads and downloads, newest first, with what each state allows.
class TransfersScreen extends ConsumerWidget {
  const TransfersScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = SfmLocalizations.of(context);
    final manager = ref.watch(transferManagerProvider);
    final transfers = [...ref.watch(transfersProvider).value ?? manager.current]
      ..sort((a, b) => b.createdAt.compareTo(a.createdAt));
    const finished = {TransferStatus.completed, TransferStatus.canceled};
    return SystemBack(
      onBack: () => context.go('/home'),
      child: Scaffold(
        appBar: AppBar(
          title: Text(l10n.navTransfers),
          actions: [
            TextButton(
              onPressed: transfers.any((t) => finished.contains(t.status))
                  ? () => unawaited(manager.clearFinished())
                  : null,
              child: Text(l10n.transfersClear),
            ),
          ],
        ),
        body: transfers.isEmpty
            ? SfmEmptyState(icon: Icons.swap_vert, title: l10n.transfersEmpty)
            : ListView(
                padding: const EdgeInsets.all(SfmTokens.space4),
                children: [for (final t in transfers) _TransferRow(transfer: t)],
              ),
      ),
    );
  }
}

class _TransferRow extends ConsumerWidget {
  const _TransferRow({required this.transfer});

  final Transfer transfer;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = SfmLocalizations.of(context);
    final theme = Theme.of(context);
    final locale = Localizations.localeOf(context).toLanguageTag();
    final manager = ref.read(transferManagerProvider);
    final t = transfer;
    final progress = l10n.transferProgress(
      formatBytes(t.bytesDone, locale),
      formatBytes(t.bytesTotal, locale),
    );
    final state = switch (t.status) {
      TransferStatus.queued => l10n.transferQueued,
      TransferStatus.running => null,
      TransferStatus.paused => l10n.transferPaused,
      TransferStatus.completed => l10n.transferCompleted,
      TransferStatus.canceled => l10n.transferCanceled,
      TransferStatus.failed => l10n.transferFailed(transferFailure(l10n, t.errorCode)),
    };
    Widget action(String label, Future<void> Function() run) =>
        TextButton(onPressed: () => unawaited(run()), child: Text(label));
    return Card(
      margin: const EdgeInsets.only(bottom: SfmTokens.space3),
      child: Padding(
        padding: const EdgeInsets.all(SfmTokens.space3),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Row(
              children: [
                Icon(t.kind == TransferKind.upload ? Icons.upload : Icons.download),
                const SizedBox(width: SfmTokens.space3),
                Expanded(
                  child: Text(
                    t.name,
                    style: theme.textTheme.titleSmall,
                    overflow: TextOverflow.ellipsis,
                  ),
                ),
              ],
            ),
            const SizedBox(height: SfmTokens.space2),
            // Determinate only: a bar that moves by itself would never let a frame settle.
            LinearProgressIndicator(value: t.bytesTotal > 0 ? t.bytesDone / t.bytesTotal : 0),
            const SizedBox(height: SfmTokens.space2),
            Text(progress, style: theme.textTheme.bodySmall),
            if (state != null)
              Text(
                state,
                style: theme.textTheme.bodyMedium?.copyWith(
                  color: t.status == TransferStatus.failed ? theme.colorScheme.error : null,
                ),
              ),
            Wrap(
              alignment: WrapAlignment.end,
              children: [
                if (t.status == TransferStatus.queued || t.status == TransferStatus.running) ...[
                  action(l10n.actionPause, () => manager.pause(t.id)),
                  action(l10n.actionCancel, () => manager.cancel(t.id)),
                ],
                if (t.status == TransferStatus.paused) ...[
                  action(l10n.actionResume, () => manager.resume(t.id)),
                  action(l10n.actionCancel, () => manager.cancel(t.id)),
                ],
                if (t.status == TransferStatus.failed) ...[
                  if (t.canRetry) action(l10n.actionRetry, () => manager.retry(t.id)),
                  // Giving up finishes it, for Clear finished to drop.
                  action(l10n.actionCancel, () => manager.cancel(t.id)),
                ],
                if (t.status == TransferStatus.completed && t.kind == TransferKind.download)
                  action(l10n.actionOpenWith, () => _openWith(context, ref, t.localPath)),
              ],
            ),
          ],
        ),
      ),
    );
  }

  Future<void> _openWith(BuildContext context, WidgetRef ref, String path) async {
    final l10n = SfmLocalizations.of(context);
    final messenger = ScaffoldMessenger.of(context);
    try {
      await ref.read(platformServicesProvider).openWith(path);
    } on Exception catch (e) {
      messenger.showSnackBar(SnackBar(content: Text(messageForError(l10n, e))));
    } on StateError catch (e) {
      // No app took the file: PlatformServices.openWith says so with a StateError.
      messenger.showSnackBar(SnackBar(content: Text(messageForError(l10n, e))));
    }
  }
}
