// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../l10n/sfm_localizations.dart';
import 'note_card.dart';
import 'voice_composer.dart';

/// The notes tab (id "notes"): the composer (one-tap recording and a text field) and the notes,
/// oldest first. With the route parameter note=`<id>`, that note is scrolled into view and
/// highlighted.
class NotesTab extends ConsumerWidget {
  const NotesTab({super.key, required this.file});

  final SfmFile file;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = SfmLocalizations.of(context);
    final highlighted = GoRouterState.of(context).uri.queryParameters['note'];
    // A column and not a lazy list: the highlighted note is built wherever it is, to be brought
    // into view.
    return SingleChildScrollView(
      padding: const EdgeInsets.all(SfmTokens.space4),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          VoiceComposer(fileId: file.id),
          const SizedBox(height: SfmTokens.space4),
          switch (ref.watch(fileNotesProvider(file.id))) {
            AsyncData(:final value) when value.isEmpty => SfmEmptyState(
              icon: Icons.sticky_note_2_outlined,
              title: l10n.notesEmpty,
            ),
            AsyncData(:final value) => Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              spacing: SfmTokens.space2,
              children: [
                for (final note in value)
                  NoteCard(
                    key: Key('note.${note.id}'),
                    note: note,
                    highlighted: note.id == highlighted,
                  ),
              ],
            ),
            AsyncError(:final error) => SfmErrorView(
              title: noteErrorText(l10n, error),
              retryLabel: l10n.actionRetry,
              onRetry: () => ref.invalidate(fileNotesProvider(file.id)),
            ),
            // Still: a spinner would keep a test's pumpAndSettle from ever ending.
            _ => const SizedBox(height: SfmTokens.space12),
          },
        ],
      ),
    );
  }
}
