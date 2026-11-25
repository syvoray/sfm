// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../l10n/sfm_localizations.dart';
import '../../providers.dart';
import '../../widgets/file_list.dart';
import '../../widgets/file_list_body.dart';
import '../../widgets/system_back.dart';
import '../error_messages.dart';

const _favorites = SfmFileQuery(favorite: true);

/// The signed-in user's favorite files; the star of each row takes it out.
class FavoritesScreen extends ConsumerWidget {
  const FavoritesScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = SfmLocalizations.of(context);
    final files = ref.watch(filesListProvider(_favorites));
    return SystemBack(
      onBack: () => context.go('/home'),
      child: Scaffold(
        appBar: AppBar(title: Text(l10n.navFavorites)),
        body: RefreshIndicator(
          onRefresh: () => ref.refresh(filesListProvider(_favorites).future),
          child: ListView(
            padding: const EdgeInsets.symmetric(
              horizontal: SfmTokens.space4,
              vertical: SfmTokens.space2,
            ),
            children: fileListRows(
              context: context,
              files: files,
              retry: () => ref.invalidate(filesListProvider(_favorites)),
              empty: SfmEmptyState(icon: Icons.star_outline, title: l10n.favoritesEmpty),
              row: (file) => FileListItem(
                file: file,
                onTap: () => context.go('/file/${file.id}'),
                trailing: IconButton(
                  key: Key('favorite.${file.id}'),
                  tooltip: l10n.actionUnfavorite,
                  icon: const Icon(Icons.star),
                  onPressed: () => _unfavorite(context, ref, file),
                ),
              ),
            ),
          ),
        ),
      ),
    );
  }

  Future<void> _unfavorite(BuildContext context, WidgetRef ref, SfmFile file) async {
    final l10n = SfmLocalizations.of(context);
    final messenger = ScaffoldMessenger.of(context);
    try {
      await ref.read(filesRepositoryProvider).setFavorite(file.id, false);
      ref.invalidate(filesListProvider(_favorites));
    } on Exception catch (e) {
      messenger.showSnackBar(SnackBar(content: Text(messageForError(l10n, e))));
    }
  }
}
