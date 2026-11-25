// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:intl/date_symbol_data_local.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/platform.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import 'l10n/sfm_localizations.dart';
import 'router.dart';

/// Initialises the binding before touching services (the platform constructors touch no
/// channel), opens the local cache and runs the app.
Future<void> runSfm(PlatformServices services) async {
  WidgetsFlutterBinding.ensureInitialized();
  await initializeDateFormatting();
  final cache = await DriftLocalCache.open();
  runApp(
    ProviderScope(
      overrides: [
        platformServicesProvider.overrideWithValue(services),
        localCacheProvider.overrideWithValue(cache),
      ],
      child: const SfmApp(),
    ),
  );
}

const _delegates = [SfmLocalizations.delegate, ...GlobalMaterialLocalizations.delegates];

/// The whole app; tests pump it inside a ProviderScope with their overrides.
class SfmApp extends ConsumerWidget {
  const SfmApp({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final session = ref.watch(sessionControllerProvider);
    final settings = ref.watch(settingsControllerProvider).value ?? const SfmSettings();
    final themeMode = switch (settings.themeMode) {
      SfmThemeMode.system => ThemeMode.system,
      SfmThemeMode.light => ThemeMode.light,
      SfmThemeMode.dark => ThemeMode.dark,
    };
    final locale = settings.localeTag == null ? null : Locale(settings.localeTag!);
    if (!session.hasValue && !session.hasError) {
      return MaterialApp(
        debugShowCheckedModeBanner: false,
        theme: SfmTheme.light(),
        darkTheme: SfmTheme.dark(),
        themeMode: themeMode,
        locale: locale,
        supportedLocales: SfmLocalizations.supportedLocales,
        localizationsDelegates: _delegates,
        home: const _Splash(),
      );
    }
    return MaterialApp.router(
      debugShowCheckedModeBanner: false,
      onGenerateTitle: (context) => SfmLocalizations.of(context).appTitle,
      theme: SfmTheme.light(),
      darkTheme: SfmTheme.dark(),
      themeMode: themeMode,
      locale: locale,
      supportedLocales: SfmLocalizations.supportedLocales,
      localizationsDelegates: _delegates,
      routerConfig: ref.watch(routerProvider),
    );
  }
}

/// The text logo and a spinner while the session is worked out.
class _Splash extends StatelessWidget {
  const _Splash();

  @override
  Widget build(BuildContext context) {
    final theme = Theme.of(context);
    return Scaffold(
      body: Center(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(
              SfmLocalizations.of(context).appTitle,
              style: theme.textTheme.displayMedium?.copyWith(color: theme.colorScheme.primary),
            ),
            const SizedBox(height: SfmTokens.space6),
            const CircularProgressIndicator(),
          ],
        ),
      ),
    );
  }
}
