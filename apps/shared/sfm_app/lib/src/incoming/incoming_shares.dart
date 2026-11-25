// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:io';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:intl/intl.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/platform.dart';
import 'package:sfm_core/providers.dart';

import '../l10n/sfm_localizations.dart';
import '../providers.dart';
import '../screens/error_messages.dart';

/// Listens to PlatformServices.incomingShares and offers to upload what arrives into the current
/// folder (or the personal root): files and folders through TransferManager; text as
/// `shared-text-<yyyyMMdd-HHmmss>.txt`.
class IncomingSharesListener extends ConsumerStatefulWidget {
  const IncomingSharesListener({super.key, required this.child});

  final Widget child;

  @override
  ConsumerState<IncomingSharesListener> createState() => _IncomingSharesListenerState();
}

class _IncomingSharesListenerState extends ConsumerState<IncomingSharesListener> {
  StreamSubscription<List<IncomingShare>>? _shares;

  @override
  void initState() {
    super.initState();
    _shares = ref.read(platformServicesProvider).incomingShares.listen(_offer);
  }

  @override
  void dispose() {
    unawaited(_shares?.cancel());
    super.dispose();
  }

  Future<void> _offer(List<IncomingShare> items) async {
    if (items.isEmpty || !mounted) {
      return;
    }
    final l10n = SfmLocalizations.of(context);
    final messenger = ScaffoldMessenger.of(context);
    final folder = ref.read(currentFolderProvider);
    final upload = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text(
          l10n.shareUploadTitle(
            items.length,
            folder == null || folder.parentId == null ? l10n.rootFolderName : folder.name,
          ),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(context).pop(false),
            child: Text(l10n.actionCancel),
          ),
          FilledButton(
            onPressed: () => Navigator.of(context).pop(true),
            child: Text(l10n.actionUpload),
          ),
        ],
      ),
    );
    if (upload != true || !mounted) {
      return;
    }
    final transfers = ref.read(transferManagerProvider);
    final nodes = ref.read(nodesRepositoryProvider);
    try {
      final parentId = folder?.id ?? await nodes.personalRootId();
      final files = [
        for (final item in items)
          if (item is IncomingFile) item.file,
      ];
      final ids = [if (files.isNotEmpty) ...await transfers.uploadFiles(files, parentId: parentId)];
      for (final item in items) {
        switch (item) {
          case IncomingFolder(folder: final picked):
            ids.addAll(await transfers.uploadFolder(picked, parentId: parentId));
          case IncomingText(:final text):
            ids.addAll(await transfers.uploadFiles([await _textFile(text)], parentId: parentId));
          case IncomingFile():
            break;
        }
      }
      messenger.showSnackBar(SnackBar(content: Text(l10n.uploadsStarted(ids.length))));
    } on Exception catch (e) {
      messenger.showSnackBar(SnackBar(content: Text(messageForError(l10n, e))));
    }
  }

  /// Shared text as a file of its own in a temporary folder.
  Future<PickedFile> _textFile(String text) async {
    final now = DateTime.now();
    final name = 'shared-text-${DateFormat('yyyyMMdd-HHmmss').format(now)}.txt';
    final dir = await Directory.systemTemp.createTemp('sfm-share');
    final file = File('${dir.path}/$name');
    await file.writeAsString(text);
    return PickedFile(
      path: file.path,
      name: name,
      size: await file.length(),
      modified: now,
      mimeType: 'text/plain',
    );
  }

  @override
  Widget build(BuildContext context) => widget.child;
}
