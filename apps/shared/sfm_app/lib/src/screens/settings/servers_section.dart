// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';

import '../../l10n/sfm_localizations.dart';
import '../error_messages.dart';
import 'section.dart';

/// The servers this device knows: the current one marked, a tap switches, Forget asks first, and
/// Add server opens the connect screen.
class ServersSection extends ConsumerWidget {
  const ServersSection({super.key});

  Future<void> _guard(BuildContext context, Future<void> Function() action) async {
    final l10n = SfmLocalizations.of(context);
    final messenger = ScaffoldMessenger.of(context);
    try {
      await action();
    } on Exception catch (e) {
      messenger.showSnackBar(SnackBar(content: Text(messageForError(l10n, e))));
    }
  }

  Future<void> _forget(BuildContext context, WidgetRef ref, ServerRecord server) async {
    final l10n = SfmLocalizations.of(context);
    final session = ref.read(sessionControllerProvider.notifier);
    final sure = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        content: Text(l10n.forgetServerConfirm(server.name)),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(context).pop(false),
            child: Text(l10n.actionCancel),
          ),
          FilledButton(
            onPressed: () => Navigator.of(context).pop(true),
            child: Text(l10n.actionForget),
          ),
        ],
      ),
    );
    if ((sure ?? false) && context.mounted) {
      await _guard(context, () => session.forgetServer(server.id));
    }
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = SfmLocalizations.of(context);
    final servers = ref.watch(serverConnectionProvider).value?.servers ?? const <ServerRecord>[];
    return SettingsSection(
      title: l10n.settingsServers,
      children: [
        for (final s in servers)
          ListTile(
            leading: Icon(s.current ? Icons.radio_button_checked : Icons.dns_outlined),
            title: Text(s.name),
            subtitle: Text(s.baseUrl.toString()),
            selected: s.current,
            onTap: s.current
                ? null
                : () => unawaited(
                    _guard(
                      context,
                      () => ref.read(sessionControllerProvider.notifier).switchServer(s.id),
                    ),
                  ),
            trailing: TextButton(
              onPressed: () => unawaited(_forget(context, ref, s)),
              child: Text(l10n.actionForget),
            ),
          ),
        ListTile(
          leading: const Icon(Icons.add),
          title: Text(l10n.settingsAddServer),
          onTap: () => context.go('/connect?add=1'),
        ),
      ],
    );
  }
}
