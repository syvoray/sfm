// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../l10n/sfm_localizations.dart';
import '../screens/error_messages.dart';
import '../widgets/file_list.dart';

final _similarProvider = FutureProvider.autoDispose.family<List<SfmSearchHit>, String>(
  (ref, fileId) => ref.watch(searchRepositoryProvider).similar(fileId, limit: 5),
);

/// Up to 5 files like this one (`Key('similar.<fileId>')`), each opening its file.
class SimilarFiles extends ConsumerWidget {
  const SimilarFiles({super.key, required this.fileId});

  final String fileId;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = SfmLocalizations.of(context);
    final theme = Theme.of(context);
    final muted = theme.textTheme.bodyMedium?.copyWith(color: theme.colorScheme.onSurfaceVariant);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Text(l10n.similarTitle, style: theme.textTheme.titleSmall),
        const SizedBox(height: SfmTokens.space2),
        switch (ref.watch(_similarProvider(fileId))) {
          AsyncData(:final value) when value.isEmpty => Text(l10n.similarNone, style: muted),
          AsyncData(:final value) => Column(
            children: [
              for (final hit in value)
                FileListItem(
                  key: Key('similar.${hit.file.id}'),
                  file: hit.file,
                  onTap: () => context.go('/file/${hit.file.id}'),
                ),
            ],
          ),
          AsyncError(:final error) => Text(messageForError(l10n, error), style: muted),
          // Words and not a spinner, which would keep a test's pumpAndSettle from ever ending.
          _ => SizedBox(
            height: SfmTokens.space12,
            child: Text(l10n.similarLooking, style: muted),
          ),
        },
      ],
    );
  }
}
