// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../l10n/sfm_localizations.dart';

/// A full-screen dialog saying search needs the server's search feature (P09 replaces it with
/// /search).
Future<void> showSearchUnavailable(BuildContext context) =>
    showDialog<void>(context: context, builder: (context) => const SearchUnavailableDialog());

class SearchUnavailableDialog extends StatelessWidget {
  const SearchUnavailableDialog({super.key});

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    return Dialog.fullscreen(
      child: Scaffold(
        appBar: AppBar(leading: CloseButton(onPressed: () => Navigator.of(context).pop())),
        body: SfmEmptyState(
          icon: Icons.search_off,
          title: l10n.searchUnavailableTitle,
          message: l10n.searchUnavailableBody,
        ),
      ),
    );
  }
}
