// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../extension_points.dart';
import '../ai/file_location.dart';
import '../ai/labels.dart';
import '../l10n/sfm_localizations.dart';
import '../widgets/thumbnail_image.dart';

/// The icon of a passage's kind.
IconData matchIcon(SfmMatchKind kind) => switch (kind) {
  SfmMatchKind.content => Icons.description_outlined,
  SfmMatchKind.transcript => Icons.play_arrow,
  SfmMatchKind.visual => Icons.visibility_outlined,
  SfmMatchKind.note => Icons.mic_none,
  SfmMatchKind.card => Icons.badge_outlined,
};

/// A search hit: the file as the lists show it (thumbnail, name, its badges), then its passages
/// (up to 3, `Key('search.match.<chunkId>')`), each opening the file where it is.
class HitTile extends ConsumerWidget {
  const HitTile({super.key, required this.hit});

  final SfmSearchHit hit;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = SfmLocalizations.of(context);
    final theme = Theme.of(context);
    final file = hit.file;
    final badges = [
      for (final build in ref.watch(fileBadgeBuildersProvider)) ?build(context, file),
    ];
    return Padding(
      padding: const EdgeInsets.symmetric(vertical: SfmTokens.space1),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          SfmFileRow(
            title: file.name,
            leading: FileThumbnail(
              nodeId: file.id,
              versionId: file.versionId,
              mediaKind: file.mediaKind,
              mime: file.mime,
            ),
            badges: badges,
            onTap: () => context.go('/file/${file.id}'),
          ),
          // Up to 3: the contract caps them.
          for (final match in hit.matches)
            InkWell(
              key: Key('search.match.${match.chunkId}'),
              borderRadius: BorderRadius.circular(SfmTokens.radiusSmall),
              onTap: () => context.go(fileLocation(file.id, locator: match.locator)),
              child: Padding(
                padding: const EdgeInsetsDirectional.fromSTEB(
                  SfmTokens.space12 + SfmTokens.space4,
                  SfmTokens.space1,
                  SfmTokens.space4,
                  SfmTokens.space1,
                ),
                child: Row(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  spacing: SfmTokens.space2,
                  children: [
                    Icon(matchIcon(match.kind), size: 18, color: theme.colorScheme.primary),
                    Text(
                      locatorText(l10n, match.kind, match.locator),
                      style: theme.textTheme.labelLarge?.copyWith(color: theme.colorScheme.primary),
                    ),
                    Expanded(
                      child: Text(
                        match.text,
                        maxLines: 2,
                        overflow: TextOverflow.ellipsis,
                        style: theme.textTheme.bodyMedium,
                      ),
                    ),
                  ],
                ),
              ),
            ),
        ],
      ),
    );
  }
}
