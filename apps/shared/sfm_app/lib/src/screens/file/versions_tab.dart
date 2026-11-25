// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../formatting.dart';
import '../../l10n/sfm_localizations.dart';
import '../../providers.dart';
import '../error_messages.dart';

/// A file's versions.
final versionsProvider = FutureProvider.autoDispose.family<List<SfmVersion>, String>(
  (ref, fileId) => ref.watch(filesRepositoryProvider).versions(fileId),
);

/// The versions, newest first: the current one marked, the others restorable.
class VersionsTab extends ConsumerStatefulWidget {
  const VersionsTab({super.key, required this.file});

  final SfmFile file;

  @override
  ConsumerState<VersionsTab> createState() => _VersionsTabState();
}

class _VersionsTabState extends ConsumerState<VersionsTab> {
  var _restoring = false;

  Future<void> _restore(SfmVersion version) async {
    final l10n = SfmLocalizations.of(context);
    final messenger = ScaffoldMessenger.of(context);
    // The lists are dropped also when the user has moved on before the answer: not with ref.
    final container = ProviderScope.containerOf(context, listen: false);
    setState(() => _restoring = true);
    try {
      await container.read(filesRepositoryProvider).restoreVersion(widget.file.id, version.id);
      container
        ..invalidate(versionsProvider(widget.file.id))
        ..invalidate(fileProvider(widget.file.id));
    } on Exception catch (e) {
      messenger.showSnackBar(SnackBar(content: Text(messageForError(l10n, e))));
    } finally {
      if (mounted) {
        setState(() => _restoring = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final locale = Localizations.localeOf(context).toLanguageTag();
    return switch (ref.watch(versionsProvider(widget.file.id))) {
      AsyncData(:final value) => ListView(
        children: [
          if (_restoring) const LinearProgressIndicator(),
          for (final v in [...value]..sort((a, b) => b.versionNo.compareTo(a.versionNo)))
            ListTile(
              title: Text(l10n.versionLabel(v.versionNo)),
              subtitle: Text(
                l10n.fileSubtitle(
                  formatBytes(v.size, locale),
                  formatDateTime(v.clientMTime ?? v.createdAt, locale),
                ),
              ),
              trailing: v.current
                  ? SfmStatusBadge(label: l10n.versionCurrent, tone: SfmTone.success)
                  : TextButton(
                      onPressed: _restoring ? null : () => _restore(v),
                      child: Text(l10n.versionRestore),
                    ),
            ),
        ],
      ),
      AsyncError(:final error) => SfmErrorView(
        title: messageForError(l10n, error),
        retryLabel: l10n.actionRetry,
        onRetry: () => ref.invalidate(versionsProvider(widget.file.id)),
      ),
      _ => const Center(child: CircularProgressIndicator()),
    };
  }
}
