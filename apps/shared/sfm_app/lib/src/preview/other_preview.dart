// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../formatting.dart';
import '../l10n/sfm_localizations.dart';
import '../screens/file/file_actions.dart';
import '../widgets/thumbnail_image.dart';

/// For files the app cannot show: what they are, Open with and Download. [message] replaces
/// fileNoPreview (a video on a system with no player that fits the licence rule).
class OtherPreview extends ConsumerWidget {
  const OtherPreview({super.key, required this.file, this.message});

  final SfmFile file;
  final String? message;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = SfmLocalizations.of(context);
    final theme = Theme.of(context);
    final locale = Localizations.localeOf(context).toLanguageTag();
    return Center(
      child: SingleChildScrollView(
        padding: const EdgeInsets.all(SfmTokens.space6),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            FileThumbnail(
              nodeId: file.id,
              versionId: file.versionId,
              mediaKind: file.mediaKind,
              mime: file.mime,
              size: 96,
            ),
            const SizedBox(height: SfmTokens.space4),
            Text(
              message ?? l10n.fileNoPreview,
              textAlign: TextAlign.center,
              style: theme.textTheme.titleMedium,
            ),
            const SizedBox(height: SfmTokens.space2),
            Text(
              l10n.fileSubtitle(formatBytes(file.size, locale), file.mime),
              style: theme.textTheme.bodyMedium?.copyWith(
                color: theme.colorScheme.onSurfaceVariant,
              ),
            ),
            const SizedBox(height: SfmTokens.space6),
            Wrap(
              spacing: SfmTokens.space3,
              runSpacing: SfmTokens.space3,
              alignment: WrapAlignment.center,
              children: [
                FilledButton.icon(
                  key: const Key('file.openWith'),
                  onPressed: () => unawaited(openWithPlatform(context, ref, file)),
                  icon: const Icon(Icons.open_in_new),
                  label: Text(l10n.actionOpenWith),
                ),
                OutlinedButton.icon(
                  onPressed: () => unawaited(downloadFile(context, ref, file)),
                  icon: const Icon(Icons.download_outlined),
                  label: Text(l10n.actionDownload),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}
