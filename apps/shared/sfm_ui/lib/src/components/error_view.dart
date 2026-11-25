// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';

import 'notice.dart';

/// Something went wrong; the retry button appears only with both onRetry and retryLabel.
class SfmErrorView extends StatelessWidget {
  const SfmErrorView({super.key, required this.title, this.message, this.onRetry, this.retryLabel});

  final String title;
  final String? message;
  final VoidCallback? onRetry;
  final String? retryLabel;

  @override
  Widget build(BuildContext context) {
    final retry = onRetry;
    final label = retryLabel;
    return Notice(
      icon: Icons.error_outline,
      iconColor: Theme.of(context).colorScheme.error,
      title: title,
      message: message,
      action: retry == null || label == null
          ? null
          : FilledButton.tonal(onPressed: retry, child: Text(label)),
    );
  }
}
