// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/platform.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';

import '../../l10n/sfm_localizations.dart';
import '../../providers.dart';
import '../error_messages.dart';
import 'folder_picker.dart';
import 'name_dialog.dart';

/// What the browser does to nodes. An error goes to a snack bar through messageForError; a change
/// drops the lists that may show it. Made for one gesture: it keeps the context it was made with.
class NodeActions {
  NodeActions(this._context)
    : _container = ProviderScope.containerOf(_context, listen: false),
      _l10n = SfmLocalizations.of(_context),
      _messenger = ScaffoldMessenger.of(_context);

  final BuildContext _context;
  final ProviderContainer _container;
  final SfmLocalizations _l10n;
  final ScaffoldMessengerState _messenger;

  NodesRepository get _nodes => _container.read(nodesRepositoryProvider);
  TransferManager get _transfers => _container.read(transferManagerProvider);
  PlatformServices get _platform => _container.read(platformServicesProvider);

  Future<void> newFolder(String parentId) async {
    final name = await showNameDialog(
      _context,
      title: _l10n.actionNewFolder,
      label: _l10n.folderNameLabel,
      action: _l10n.actionCreate,
    );
    if (name != null) {
      await _change(() => _nodes.createFolder(parentId, name));
    }
  }

  Future<void> rename(SfmNode node) async {
    final name = await showNameDialog(
      _context,
      title: _l10n.actionRename,
      label: _l10n.nameLabel,
      action: _l10n.actionSave,
      initial: node.name,
      selectBaseName: !node.isFolder,
    );
    if (name != null && name != node.name) {
      await _change(() => _nodes.rename(node.id, name));
    }
  }

  /// Asks for the folder, starting at [from].
  Future<void> move(List<SfmNode> nodes, String from) async {
    final to = await showFolderPicker(
      _context,
      startId: from,
      action: _l10n.moveHere,
      exclude: _folders(nodes),
    );
    if (to != null) {
      await moveTo(nodes, to);
    }
  }

  /// Moves what is not already in [folderId], and is not that folder.
  Future<void> moveTo(List<SfmNode> nodes, String folderId) => _change(() async {
    for (final n in nodes) {
      if (n.id != folderId && n.parentId != folderId) {
        await _nodes.move(n.id, folderId);
      }
    }
  });

  Future<void> copy(List<SfmNode> nodes, String from) async {
    final to = await showFolderPicker(
      _context,
      startId: from,
      action: _l10n.copyHere,
      exclude: _folders(nodes),
    );
    if (to != null) {
      await _change(() async {
        for (final n in nodes) {
          await _nodes.copy(n.id, to);
        }
      });
    }
  }

  Future<void> trash(List<SfmNode> nodes) => _change(() async {
    for (final n in nodes) {
      await _nodes.trash(n.id);
    }
  });

  Future<void> download(List<SfmNode> nodes) => _report(() async {
    for (final n in nodes) {
      if (n.file case final file?) {
        await _transfers.download(file);
      }
    }
  });

  Future<void> uploadFiles(String parentId) => _report(() async {
    final picked = await _platform.pickFiles();
    if (picked.isNotEmpty) {
      _started(await _transfers.uploadFiles(picked, parentId: parentId));
    }
  });

  Future<void> uploadFolder(String parentId) => _report(() async {
    final folder = await _platform.pickFolder();
    if (folder != null) {
      _started(await _transfers.uploadFolder(folder, parentId: parentId));
    }
  });

  void _started(List<String> ids) =>
      _messenger.showSnackBar(SnackBar(content: Text(_l10n.uploadsStarted(ids.length))));

  Set<String> _folders(List<SfmNode> nodes) => {
    for (final n in nodes)
      if (n.isFolder) n.id,
  };

  /// Runs [action] and drops the lists it may have changed, also when it failed half way.
  Future<void> _change(Future<void> Function() action) async {
    try {
      await _report(action);
    } finally {
      _container
        ..invalidate(childrenProvider)
        ..invalidate(nodeProvider)
        ..invalidate(filesListProvider)
        ..invalidate(trashProvider);
    }
  }

  Future<void> _report(Future<void> Function() action) async {
    try {
      await action();
    } on Exception catch (e) {
      _messenger.showSnackBar(SnackBar(content: Text(messageForError(_l10n, e))));
    }
  }
}
