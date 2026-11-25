// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../extension_points.dart';
import '../formatting.dart';
import '../l10n/sfm_localizations.dart';
import 'thumbnail_image.dart';

/// One file as an SfmFileRow: thumbnail, name, `<size> · <date>`, the badges of
/// fileBadgeBuildersProvider.
class FileListItem extends ConsumerWidget {
  const FileListItem({super.key, required this.file, this.onTap, this.trailing});

  final SfmFile file;
  final VoidCallback? onTap;
  final Widget? trailing;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final locale = Localizations.localeOf(context).toLanguageTag();
    return SfmFileRow(
      title: file.name,
      subtitle: SfmLocalizations.of(context)
          .fileSubtitle(formatBytes(file.size, locale), formatDateTime(file.updatedAt, locale)),
      leading: FileThumbnail(
        nodeId: file.id,
        versionId: file.versionId,
        mediaKind: file.mediaKind,
        mime: file.mime,
      ),
      badges: [for (final build in ref.watch(fileBadgeBuildersProvider)) ?build(context, file)],
      trailing: trailing,
      onTap: onTap,
    );
  }
}
