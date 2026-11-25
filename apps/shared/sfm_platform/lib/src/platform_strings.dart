// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:ui';

import 'l10n/platform_localizations.dart';
import 'transfers/plugin_transfer_engine.dart';

/// Portuguese for any 'pt' locale, English otherwise. Defaults to the system locale.
PlatformLocalizations platformStrings([Locale? locale]) => lookupPlatformLocalizations(
  (locale ?? PlatformDispatcher.instance.locale).languageCode == 'pt'
      ? const Locale('pt')
      : const Locale('en'),
);

/// Notification texts for the transfer plugin; the file name is its token {displayName}.
TransferTexts transferTexts(PlatformLocalizations strings) => TransferTexts(
  uploading: strings.transferUploading('{displayName}'),
  downloading: strings.transferDownloading('{displayName}'),
  finished: strings.transferFinished('{displayName}'),
  failed: strings.transferFailed('{displayName}'),
);
