// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';

import '../../l10n/sfm_localizations.dart';
import '../../providers.dart';
import '../error_messages.dart';

/// Picks a folder for a move or a copy: it opens at [startId], goes into subfolders and up to the
/// root; the folders in [exclude] (the ones being moved) can be neither picked nor opened.
Future<String?> showFolderPicker(
  BuildContext context, {
  required String startId,
  required String action,
  Set<String> exclude = const {},
}) => showDialog<String>(
  context: context,
  builder: (context) => FolderPickerDialog(startId: startId, action: action, exclude: exclude),
);

class FolderPickerDialog extends ConsumerStatefulWidget {
  const FolderPickerDialog({
    super.key,
    required this.startId,
    required this.action,
    this.exclude = const {},
  });

  final String startId;
  final String action;
  final Set<String> exclude;

  @override
  ConsumerState<FolderPickerDialog> createState() => _FolderPickerDialogState();
}

class _FolderPickerDialogState extends ConsumerState<FolderPickerDialog> {
  late String _folderId = widget.startId;

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final folder = ref.watch(nodeProvider(_folderId)).value?.value;
    final children = ref.watch(childrenProvider(ChildrenQuery(_folderId)));
    final parentId = folder?.parentId;
    return AlertDialog(
      title: Row(
        children: [
          if (parentId != null)
            IconButton(
              tooltip: MaterialLocalizations.of(context).backButtonTooltip,
              icon: const Icon(Icons.arrow_upward),
              onPressed: () => setState(() => _folderId = parentId),
            ),
          Expanded(
            child: Text(
              folder == null ? '' : (folder.parentId == null ? l10n.rootFolderName : folder.name),
              overflow: TextOverflow.ellipsis,
            ),
          ),
        ],
      ),
      content: SizedBox(
        width: 400,
        height: 320,
        child: switch (children) {
          AsyncData(:final value) => ListView(
            children: [
              for (final n in value.value.items.where((n) => n.isFolder))
                ListTile(
                  leading: const Icon(Icons.folder_outlined),
                  title: Text(n.name),
                  enabled: !widget.exclude.contains(n.id),
                  onTap: () => setState(() => _folderId = n.id),
                ),
            ],
          ),
          AsyncError(:final error) => Center(child: Text(messageForError(l10n, error))),
          _ => const Center(child: CircularProgressIndicator()),
        },
      ),
      actions: [
        TextButton(onPressed: () => Navigator.of(context).pop(), child: Text(l10n.actionCancel)),
        FilledButton(
          onPressed: () => Navigator.of(context).pop(_folderId),
          child: Text(widget.action),
        ),
      ],
    );
  }
}
