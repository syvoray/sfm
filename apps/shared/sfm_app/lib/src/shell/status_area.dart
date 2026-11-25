// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../l10n/sfm_localizations.dart';

/// "Not encrypted" while the current server is reached over plain HTTP.
class InsecureIndicator extends ConsumerWidget {
  const InsecureIndicator({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final server = ref.watch(serverConnectionProvider).value?.current;
    if (server == null || server.baseUrl.scheme != 'http') {
      return const SizedBox.shrink();
    }
    final l10n = SfmLocalizations.of(context);
    return Padding(
      padding: const EdgeInsets.all(SfmTokens.space1),
      child: Tooltip(
        message: l10n.insecureTooltip,
        child: SfmStatusBadge(
          label: l10n.insecureBadge,
          tone: SfmTone.warning,
          icon: Icons.lock_open,
        ),
      ),
    );
  }
}

/// "Offline" while the lists come from what was saved on the device.
class OfflineIndicator extends ConsumerWidget {
  const OfflineIndicator({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final session = ref.watch(sessionControllerProvider).value;
    if (session is! SignedIn || !session.offline) {
      return const SizedBox.shrink();
    }
    return Padding(
      padding: const EdgeInsets.all(SfmTokens.space1),
      child: SfmStatusBadge(
        label: SfmLocalizations.of(context).offlineBadge,
        icon: Icons.cloud_off,
      ),
    );
  }
}
