// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../formatting.dart';
import '../../l10n/sfm_localizations.dart';
import 'tag_editor.dart';

/// Where the file is, its size, type and dates, its version and its tags.
class DetailsTab extends StatelessWidget {
  const DetailsTab({super.key, required this.file});

  final SfmFile file;

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final theme = Theme.of(context);
    final locale = Localizations.localeOf(context).toLanguageTag();
    Widget fact(String label, String value) => ListTile(
      title: Text(label, style: theme.textTheme.labelMedium),
      subtitle: SelectableText(value, style: theme.textTheme.bodyLarge),
    );
    return ListView(
      padding: const EdgeInsets.symmetric(vertical: SfmTokens.space2),
      children: [
        fact(l10n.detailsPath, file.path),
        fact(l10n.detailsSize, formatBytes(file.size, locale)),
        fact(l10n.detailsType, file.mime),
        // The time on the device the file came from, when it was sent; else the server's.
        fact(l10n.detailsModified, formatDateTime(file.clientMTime ?? file.updatedAt, locale)),
        fact(l10n.detailsCreated, formatDateTime(file.createdAt, locale)),
        fact(l10n.detailsVersion, file.versionNo.toString()),
        Padding(
          padding: const EdgeInsets.fromLTRB(
            SfmTokens.space4,
            SfmTokens.space4,
            SfmTokens.space4,
            SfmTokens.space2,
          ),
          child: Text(l10n.detailsTags, style: theme.textTheme.titleSmall),
        ),
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: SfmTokens.space4),
          child: TagEditor(file: file),
        ),
      ],
    );
  }
}
