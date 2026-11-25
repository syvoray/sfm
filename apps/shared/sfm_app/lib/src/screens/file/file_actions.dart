// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';

import '../../l10n/sfm_localizations.dart';
import '../error_messages.dart';

/// Opens a local copy of [file] with the system's app for it (downloading it first when the
/// device has none).
Future<void> openWithPlatform(BuildContext context, WidgetRef ref, SfmFile file) async {
  final l10n = SfmLocalizations.of(context);
  final messenger = ScaffoldMessenger.of(context);
  final files = ref.read(filesRepositoryProvider);
  final platform = ref.read(platformServicesProvider);
  try {
    await platform.openWith(await files.localCopy(file));
  } on Exception catch (e) {
    messenger.showSnackBar(SnackBar(content: Text(messageForError(l10n, e))));
  } on StateError catch (e) {
    // No app took the file: PlatformServices.openWith says so with a StateError.
    messenger.showSnackBar(SnackBar(content: Text(messageForError(l10n, e))));
  }
}

/// Queues a download of [file] (the Transfers screen follows it).
Future<void> downloadFile(BuildContext context, WidgetRef ref, SfmFile file) async {
  final l10n = SfmLocalizations.of(context);
  final messenger = ScaffoldMessenger.of(context);
  try {
    await ref.read(transferManagerProvider).download(file);
  } on Exception catch (e) {
    messenger.showSnackBar(SnackBar(content: Text(messageForError(l10n, e))));
  }
}
