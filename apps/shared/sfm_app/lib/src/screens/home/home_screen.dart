// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../../extension_points.dart';
import '../../l10n/sfm_localizations.dart';
import '../../providers.dart';
import '../../widgets/file_list.dart';
import '../../widgets/file_list_body.dart';
import '../error_messages.dart';

/// Search, the shortcuts by kind (/home?kind=...), the recent files and an upload button.
class HomeScreen extends ConsumerWidget {
  const HomeScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = SfmLocalizations.of(context);
    final kindName = GoRouterState.of(context).uri.queryParameters['kind'];
    final kind = SfmMediaKind.values.asNameMap()[kindName];
    final query = SfmFileQuery(mediaKind: kind);
    final files = ref.watch(filesListProvider(query));
    final shortcuts = [
      (SfmMediaKind.document, Icons.description_outlined, l10n.kindDocuments),
      (SfmMediaKind.image, Icons.photo_outlined, l10n.kindPhotos),
      (SfmMediaKind.audio, Icons.audiotrack_outlined, l10n.kindAudio),
      (SfmMediaKind.video, Icons.movie_outlined, l10n.kindVideo),
    ];
    return Scaffold(
      appBar: AppBar(title: Text(l10n.navHome)),
      floatingActionButton: FloatingActionButton(
        // No hero: the shell keeps every branch built, and two buttons with the default tag in
        // one route fail when it leaves (sign out); these have nowhere to fly to.
        heroTag: null,
        tooltip: l10n.actionUploadFiles,
        onPressed: () => _upload(context, ref),
        child: const Icon(Icons.upload_file),
      ),
      body: RefreshIndicator(
        onRefresh: () => ref.refresh(filesListProvider(query).future),
        child: ListView(
          padding: const EdgeInsets.fromLTRB(
            SfmTokens.space4,
            SfmTokens.space2,
            SfmTokens.space4,
            SfmTokens.space16,
          ),
          children: [
            SfmSearchField(
              hintText: l10n.homeSearchHint,
              onSubmitted: (text) => ref.read(searchSubmitHandlerProvider)(context, text),
            ),
            const SizedBox(height: SfmTokens.space4),
            Wrap(
              spacing: SfmTokens.space2,
              runSpacing: SfmTokens.space2,
              children: [
                for (final (k, icon, label) in shortcuts)
                  SfmChip(
                    label: label,
                    icon: icon,
                    selected: k == kind,
                    onPressed: () => context.go(k == kind ? '/home' : '/home?kind=${k.name}'),
                  ),
              ],
            ),
            const SizedBox(height: SfmTokens.space6),
            Text(l10n.homeRecent, style: Theme.of(context).textTheme.titleMedium),
            const SizedBox(height: SfmTokens.space2),
            ...fileListRows(
              context: context,
              files: files,
              retry: () => ref.invalidate(filesListProvider(query)),
              empty: SfmEmptyState(icon: Icons.cloud_upload_outlined, title: l10n.homeEmpty),
              row: (file) => FileListItem(file: file, onTap: () => context.go('/file/${file.id}')),
            ),
          ],
        ),
      ),
    );
  }

  /// Picks files and queues them for the root of the personal space.
  Future<void> _upload(BuildContext context, WidgetRef ref) async {
    final l10n = SfmLocalizations.of(context);
    final messenger = ScaffoldMessenger.of(context);
    try {
      final picked = await ref.read(platformServicesProvider).pickFiles();
      if (picked.isEmpty) {
        return;
      }
      final root = await ref.read(nodesRepositoryProvider).personalRootId();
      final ids = await ref.read(transferManagerProvider).uploadFiles(picked, parentId: root);
      messenger.showSnackBar(SnackBar(content: Text(l10n.uploadsStarted(ids.length))));
    } on Exception catch (e) {
      messenger.showSnackBar(SnackBar(content: Text(messageForError(l10n, e))));
    }
  }
}
