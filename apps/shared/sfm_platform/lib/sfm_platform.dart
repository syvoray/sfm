// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// Platform services shared by the SFM apps: what the five platform projects have in common.
library;

export 'src/buffered_broadcast.dart';
export 'src/core_transfers.dart';
export 'src/desktop_platform_services.dart';
export 'src/desktop_shortcuts.dart';
export 'src/drop_inbox.dart';
export 'src/file_opener.dart';
export 'src/file_pickers.dart';
export 'src/file_revealer.dart';
export 'src/folder_walker.dart';
export 'src/l10n/platform_localizations.dart' show PlatformLocalizations;
export 'src/local_notifier.dart';
export 'src/mobile_platform_services.dart';
export 'src/models.dart';
export 'src/native_channel.dart';
export 'src/platform_strings.dart';
export 'src/share_inbox.dart';
export 'src/smoke.dart';
export 'src/transfers/offset_probe.dart';
export 'src/transfers/plugin_transfer_engine.dart'
    show PluginTransferEngine, TransferTexts, downloadGroup, lastUploadGroup, uploadGroup;
export 'src/transfers/resumable_transfers.dart';
export 'src/transfers/transfer_engine.dart';
export 'src/transfers/transfer_journal.dart';
