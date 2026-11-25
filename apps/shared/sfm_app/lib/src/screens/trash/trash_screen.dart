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
import '../../widgets/thumbnail_image.dart';
import '../error_messages.dart';

/// What was moved to the trash: each item can come back or go for good (after a confirmation).
class TrashScreen extends ConsumerStatefulWidget {
  const TrashScreen({super.key});

  @override
  ConsumerState<TrashScreen> createState() => _TrashScreenState();
}

class _TrashScreenState extends ConsumerState<TrashScreen> {
  var _busy = false;

  Future<void> _run(Future<void> Function(NodesRepository nodes) action) async {
    final l10n = SfmLocalizations.of(context);
    final messenger = ScaffoldMessenger.of(context);
    setState(() => _busy = true);
    try {
      await action(ref.read(nodesRepositoryProvider));
    } on Exception catch (e) {
      messenger.showSnackBar(SnackBar(content: Text(messageForError(l10n, e))));
    } finally {
      ref
        ..invalidate(trashProvider)
        ..invalidate(childrenProvider)
        ..invalidate(filesListProvider);
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  Future<void> _purge(SfmNode node) async {
    final l10n = SfmLocalizations.of(context);
    final scheme = Theme.of(context).colorScheme;
    final sure = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        content: Text(l10n.trashPurgeConfirm(node.name)),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(context).pop(false),
            child: Text(l10n.actionCancel),
          ),
          FilledButton(
            style: FilledButton.styleFrom(
              backgroundColor: scheme.error,
              foregroundColor: scheme.onError,
            ),
            onPressed: () => Navigator.of(context).pop(true),
            child: Text(l10n.actionDeleteForever),
          ),
        ],
      ),
    );
    if (sure ?? false) {
      await _run((nodes) => nodes.purge(node.id));
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final locale = Localizations.localeOf(context).toLanguageTag();
    final trash = ref.watch(trashProvider);
    return SystemBack(
      onBack: () => context.go('/home'),
      child: Scaffold(
        appBar: AppBar(title: Text(l10n.navTrash)),
        body: RefreshIndicator(
          onRefresh: () => ref.refresh(trashProvider.future),
          child: ListView(
            padding: const EdgeInsets.symmetric(vertical: SfmTokens.space2),
            children: [
              // While a restore or a deletion goes to the server.
              if (_busy) const LinearProgressIndicator(),
              ...switch (trash) {
                AsyncData(:final value) when value.isEmpty => [
                  SfmEmptyState(icon: Icons.delete_outline, title: l10n.trashEmpty),
                ],
                AsyncData(:final value) => [
                  for (final n in value)
                    Padding(
                      padding: const EdgeInsets.symmetric(horizontal: SfmTokens.space4),
                      child: SfmFileRow(
                        title: n.name,
                        subtitle: formatDateTime(n.trashedAt ?? n.updatedAt, locale),
                        leading: FileThumbnail(
                          nodeId: n.id,
                          versionId: n.currentVersionId,
                          mediaKind: n.file?.mediaKind,
                          mime: n.mime,
                          isFolder: n.isFolder,
                        ),
                        trailing: Row(
                          mainAxisSize: MainAxisSize.min,
                          children: [
                            IconButton(
                              key: Key('trash.restore.${n.id}'),
                              tooltip: l10n.actionRestore,
                              icon: const Icon(Icons.restore_from_trash),
                              onPressed: _busy
                                  ? null
                                  : () => unawaited(_run((nodes) => nodes.restore(n.id))),
                            ),
                            IconButton(
                              key: Key('trash.purge.${n.id}'),
                              tooltip: l10n.actionDeleteForever,
                              icon: const Icon(Icons.delete_forever),
                              onPressed: _busy ? null : () => unawaited(_purge(n)),
                            ),
                          ],
                        ),
                      ),
                    ),
                ],
                AsyncError(:final error) => [
                  SfmErrorView(
                    title: messageForError(l10n, error),
                    retryLabel: l10n.actionRetry,
                    onRetry: () => ref.invalidate(trashProvider),
                  ),
                ],
                _ => [
                  const Padding(
                    padding: EdgeInsets.all(SfmTokens.space8),
                    child: Center(child: CircularProgressIndicator()),
                  ),
                ],
              },
            ],
          ),
        ),
      ),
    );
  }
}
