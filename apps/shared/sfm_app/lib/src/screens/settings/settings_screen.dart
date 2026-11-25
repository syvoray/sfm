// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../../extension_points.dart';
import '../../l10n/sfm_localizations.dart';
import '../../widgets/system_back.dart';
import 'downloads_section.dart';
import 'section.dart';
import 'servers_section.dart';
import 'sessions_section.dart';

/// Theme, language, downloaded files, servers, sessions, the admin pages on phones, sign out and
/// the versions.
class SettingsScreen extends ConsumerWidget {
  const SettingsScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = SfmLocalizations.of(context);
    final settings = ref.watch(settingsControllerProvider).value ?? const SfmSettings();
    final controller = ref.read(settingsControllerProvider.notifier);
    final session = ref.watch(sessionControllerProvider).value;
    final admin = session is SignedIn && session.user.isAdmin;
    final serverVersion = ref.watch(serverInfoProvider).value?.version ?? '-';
    return SystemBack(
      onBack: () => context.go('/home'),
      child: Scaffold(
        appBar: AppBar(title: Text(l10n.navSettings)),
        body: LayoutBuilder(
          builder: (context, constraints) => ListView(
            padding: const EdgeInsets.only(bottom: SfmTokens.space8),
            children: [
              SettingsSection(
                title: l10n.settingsTheme,
                children: [
                  SettingsControl(
                    child: SegmentedButton<SfmThemeMode>(
                      showSelectedIcon: false,
                      segments: [
                        ButtonSegment(value: SfmThemeMode.system, label: Text(l10n.themeSystem)),
                        ButtonSegment(value: SfmThemeMode.light, label: Text(l10n.themeLight)),
                        ButtonSegment(value: SfmThemeMode.dark, label: Text(l10n.themeDark)),
                      ],
                      selected: {settings.themeMode},
                      onSelectionChanged: (choice) =>
                          unawaited(controller.setThemeMode(choice.single)),
                    ),
                  ),
                ],
              ),
              SettingsSection(
                title: l10n.settingsLanguage,
                children: [
                  SettingsControl(
                    // '' stands for the system's language.
                    child: SegmentedButton<String>(
                      showSelectedIcon: false,
                      segments: [
                        ButtonSegment(value: '', label: Text(l10n.languageSystem)),
                        ButtonSegment(value: 'en', label: Text(l10n.languageEnglish)),
                        ButtonSegment(value: 'pt', label: Text(l10n.languagePortuguese)),
                      ],
                      selected: {settings.localeTag ?? ''},
                      onSelectionChanged: (choice) => unawaited(
                        controller.setLocaleTag(choice.single.isEmpty ? null : choice.single),
                      ),
                    ),
                  ),
                ],
              ),
              const DownloadsSection(),
              const ServersSection(),
              const SessionsSection(),
              // Below 600 px the admin pages have no place in the navigation bar.
              if (admin && constraints.maxWidth < SfmBreakpoints.medium)
                SettingsSection(
                  title: l10n.navAdmin,
                  children: [
                    for (final section in ref.watch(adminSectionsProvider))
                      ListTile(
                        leading: Icon(section.icon),
                        title: Text(section.label(context)),
                        onTap: () => context.go(section.route),
                      ),
                  ],
                ),
              const SizedBox(height: SfmTokens.space4),
              ListTile(
                leading: const Icon(Icons.logout),
                title: Text(l10n.actionSignOut),
                onTap: () => unawaited(ref.read(sessionControllerProvider.notifier).signOut()),
              ),
              SettingsSection(
                title: l10n.settingsAbout,
                children: [
                  ListTile(
                    title: Text(l10n.aboutVersions(ref.watch(appVersionProvider), serverVersion)),
                  ),
                ],
              ),
            ],
          ),
        ),
      ),
    );
  }
}
