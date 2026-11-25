// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';

import '../../formatting.dart';
import '../../l10n/sfm_localizations.dart';
import '../../providers.dart';
import 'section.dart';

const _mib = 1024 * 1024;

/// The limits offered for the downloaded files.
const downloadLimits = [256 * _mib, 1024 * _mib, 4096 * _mib, 16384 * _mib];

/// What the downloaded files take of their limit, the limit, and Clear.
class DownloadsSection extends ConsumerWidget {
  const DownloadsSection({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = SfmLocalizations.of(context);
    final locale = Localizations.localeOf(context).toLanguageTag();
    final limit =
        ref.watch(settingsControllerProvider).value?.downloadsLimit ?? defaultDownloadsLimit;
    final used = ref.watch(downloadsSizeProvider).value ?? 0;
    return SettingsSection(
      title: l10n.settingsDownloads,
      children: [
        ListTile(
          title: Text(
            l10n.settingsDownloadsUsage(formatBytes(used, locale), formatBytes(limit, locale)),
          ),
          trailing: TextButton(
            onPressed: used == 0
                ? null
                : () async {
                    await ref.read(localCacheProvider).clearDownloads();
                    ref.invalidate(downloadsSizeProvider);
                  },
            child: Text(l10n.actionClear),
          ),
        ),
        SettingsControl(
          child: SegmentedButton<int>(
            showSelectedIcon: false,
            segments: [
              for (final bytes in downloadLimits)
                ButtonSegment(value: bytes, label: Text(formatBytes(bytes, locale))),
            ],
            selected: {limit},
            emptySelectionAllowed: !downloadLimits.contains(limit),
            onSelectionChanged: (choice) => unawaited(
              ref.read(settingsControllerProvider.notifier).setDownloadsLimit(choice.single),
            ),
          ),
        ),
      ],
    );
  }
}
