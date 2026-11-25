// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../l10n/sfm_localizations.dart';
import '../screens/error_messages.dart';
import 'offline_banner.dart';

/// The rows of a list of files as it loads: a spinner, the error with a retry, the empty state, or
/// the offline banner and one widget per file.
List<Widget> fileListRows({
  required BuildContext context,
  required AsyncValue<Fresh<SfmPage<SfmFile>>> files,
  required VoidCallback retry,
  required Widget empty,
  required Widget Function(SfmFile file) row,
}) {
  final l10n = SfmLocalizations.of(context);
  return switch (files) {
    AsyncData(:final value) => [
      if (value.offline) const OfflineBanner(),
      if (value.value.items.isEmpty) empty else ...value.value.items.map(row),
    ],
    AsyncError(:final error) => [
      SfmErrorView(
        title: messageForError(l10n, error),
        retryLabel: l10n.actionRetry,
        onRetry: retry,
      ),
    ],
    _ => [
      const Padding(
        padding: EdgeInsets.all(SfmTokens.space8),
        child: Center(child: CircularProgressIndicator()),
      ),
    ],
  };
}
