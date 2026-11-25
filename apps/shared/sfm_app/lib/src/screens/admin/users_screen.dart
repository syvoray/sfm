// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../ai/admin_sections_bar.dart';
import '../../l10n/sfm_localizations.dart';
import '../../providers.dart';
import '../../widgets/system_back.dart';
import '../error_messages.dart';
import 'user_dialogs.dart';

/// The server's users: name, email, role and whether the account is disabled; New user, and a
/// tap edits one.
class UsersScreen extends ConsumerWidget {
  const UsersScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = SfmLocalizations.of(context);
    return SystemBack(
      onBack: () => context.go('/home'),
      child: Scaffold(
        appBar: AppBar(
          title: Text(l10n.adminUsersTitle),
          actions: [
            TextButton.icon(
              onPressed: () => unawaited(showUserDialog(context)),
              icon: const Icon(Icons.person_add_alt),
              label: Text(l10n.adminUserCreate),
            ),
          ],
        ),
        body: Column(
          children: [
            const AdminSectionsBar(current: '/admin/users'),
            Expanded(
              child: switch (ref.watch(usersProvider)) {
                AsyncData(:final value) => ListView(
                  padding: const EdgeInsets.symmetric(vertical: SfmTokens.space2),
                  children: [
                    for (final u in value)
                      ListTile(
                        leading: CircleAvatar(
                          child: Text(u.name.isEmpty ? '?' : u.name.characters.first.toUpperCase()),
                        ),
                        title: Text(u.name),
                        subtitle: Text(u.email),
                        trailing: Wrap(
                          spacing: SfmTokens.space2,
                          children: [
                            if (u.disabled) SfmStatusBadge(label: l10n.userDisabled),
                            SfmStatusBadge(
                              label: u.isAdmin ? l10n.roleAdmin : l10n.roleUser,
                              tone: u.isAdmin ? SfmTone.info : SfmTone.neutral,
                            ),
                          ],
                        ),
                        onTap: () => unawaited(showUserDialog(context, user: u)),
                      ),
                  ],
                ),
                AsyncError(:final error) => SfmErrorView(
                  title: messageForError(l10n, error),
                  retryLabel: l10n.actionRetry,
                  onRetry: () => ref.invalidate(usersProvider),
                ),
                _ => const Center(child: CircularProgressIndicator()),
              },
            ),
          ],
        ),
      ),
    );
  }
}
