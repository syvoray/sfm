// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../providers.dart';
import '../cache/local_cache.dart';
import '../value.dart';

enum SfmThemeMode { system, light, dark }

/// What the user chose in the app's settings.
class SfmSettings {
  const SfmSettings({
    this.themeMode = SfmThemeMode.system,
    this.localeTag,
    this.downloadsLimit = defaultDownloadsLimit,
  });

  final SfmThemeMode themeMode;
  final String? localeTag; // null follows the system; 'en' or 'pt'
  final int downloadsLimit;

  Map<String, Object?> get _fields => {
    'themeMode': themeMode,
    'localeTag': localeTag,
    'downloadsLimit': downloadsLimit,
  };

  @override
  bool operator ==(Object other) => other is SfmSettings && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('SfmSettings', _fields);
}

const _theme = 'settings.theme';
const _locale = 'settings.locale';
const _downloadsLimit = 'settings.downloads_limit';

/// The settings, kept in the LocalCache. Reading them gives the cache the chosen downloads limit.
class SettingsController extends AsyncNotifier<SfmSettings> {
  @override
  Future<SfmSettings> build() async {
    final cache = ref.watch(localCacheProvider);
    final locale = await cache.setting(_locale);
    final settings = SfmSettings(
      themeMode:
          SfmThemeMode.values.asNameMap()[await cache.setting(_theme)] ?? SfmThemeMode.system,
      localeTag: locale == null || locale.isEmpty ? null : locale,
      downloadsLimit:
          int.tryParse(await cache.setting(_downloadsLimit) ?? '') ?? defaultDownloadsLimit,
    );
    if (cache.downloadsLimit != settings.downloadsLimit) {
      await cache.setDownloadsLimit(settings.downloadsLimit);
    }
    return settings;
  }

  Future<void> setThemeMode(SfmThemeMode mode) async {
    await ref.read(localCacheProvider).putSetting(_theme, mode.name);
    final s = await future;
    state = AsyncData(
      SfmSettings(themeMode: mode, localeTag: s.localeTag, downloadsLimit: s.downloadsLimit),
    );
  }

  /// Null follows the system (stored as "").
  Future<void> setLocaleTag(String? tag) async {
    await ref.read(localCacheProvider).putSetting(_locale, tag ?? '');
    final s = await future;
    state = AsyncData(
      SfmSettings(themeMode: s.themeMode, localeTag: tag, downloadsLimit: s.downloadsLimit),
    );
  }

  /// Also LocalCache.setDownloadsLimit, which evicts at once when needed.
  Future<void> setDownloadsLimit(int bytes) async {
    final cache = ref.read(localCacheProvider);
    await cache.putSetting(_downloadsLimit, '$bytes');
    await cache.setDownloadsLimit(bytes);
    final s = await future;
    state = AsyncData(
      SfmSettings(themeMode: s.themeMode, localeTag: s.localeTag, downloadsLimit: bytes),
    );
  }
}
