// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../formatting.dart';
import '../../l10n/sfm_localizations.dart';
import '../../providers.dart';
import '../error_messages.dart';
import 'section.dart';

/// The account's sessions: this device's marked, the others can be ended.
class SessionsSection extends ConsumerWidget {
  const SessionsSection({super.key});

  IconData _icon(String platform) => switch (platform) {
    'android' || 'ios' => Icons.smartphone,
    'macos' || 'windows' || 'linux' => Icons.laptop,
    'cli' => Icons.terminal,
    _ => Icons.devices_other,
  };

  Future<void> _revoke(BuildContext context, WidgetRef ref, SfmSession session) async {
    final l10n = SfmLocalizations.of(context);
    final messenger = ScaffoldMessenger.of(context);
    try {
      await ref.read(apiProvider)!.auth.revokeSession(session.id);
    } on Exception catch (e) {
      messenger.showSnackBar(SnackBar(content: Text(messageForError(l10n, e))));
    } finally {
      ref.invalidate(sessionsProvider);
    }
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = SfmLocalizations.of(context);
    final locale = Localizations.localeOf(context).toLanguageTag();
    final sessions = ref.watch(sessionsProvider);
    return SettingsSection(
      title: l10n.settingsSessions,
      children: switch (sessions) {
        AsyncData(:final value) => [
          // While the list comes again (after a session ended).
          if (sessions.isLoading) const LinearProgressIndicator(),
          for (final s in value)
            ListTile(
              leading: Icon(_icon(s.platform)),
              title: Text(s.deviceName.isEmpty ? s.platform : s.deviceName),
              subtitle: Text(
                s.current ? l10n.sessionThisDevice : formatDateTime(s.lastUsedAt, locale),
              ),
              trailing: s.current
                  ? null
                  : TextButton(
                      onPressed: () => unawaited(_revoke(context, ref, s)),
                      child: Text(l10n.sessionRevoke),
                    ),
            ),
        ],
        AsyncError(:final error) => [
          SfmErrorView(
            title: messageForError(l10n, error),
            retryLabel: l10n.actionRetry,
            onRetry: () => ref.invalidate(sessionsProvider),
          ),
        ],
        _ => [const LinearProgressIndicator()],
      },
    );
  }
}
