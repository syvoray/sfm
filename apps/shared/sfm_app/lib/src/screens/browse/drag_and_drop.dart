// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter/gestures.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../l10n/sfm_localizations.dart';

/// An item that can be dragged onto a folder. From 900 px a mouse or a trackpad drags it at once,
/// while a finger scrolls the list (a held finger opens the menu, with Move to); below,
/// [LongPressDraggable] (where the long press that starts the drag also enters selection, through
/// [onDragStarted]). [nodes] is the item, or the selection it belongs to.
Widget draggableNode({
  required List<SfmNode> nodes,
  required bool wide,
  required Widget child,
  VoidCallback? onDragStarted,
}) {
  final feedback = _DragFeedback(nodes: nodes);
  return wide
      ? _PointerDraggable<List<SfmNode>>(
          data: nodes,
          feedback: feedback,
          dragAnchorStrategy: pointerDragAnchorStrategy,
          child: child,
        )
      : LongPressDraggable<List<SfmNode>>(
          data: nodes,
          feedback: feedback,
          dragAnchorStrategy: pointerDragAnchorStrategy,
          onDragStarted: onDragStarted,
          child: child,
        );
}

/// A [Draggable] that only a mouse or a trackpad starts: on a tablet in landscape, wide enough for
/// it, a swipe meant to scroll must not carry a file into the folder it ends on.
class _PointerDraggable<T extends Object> extends Draggable<T> {
  const _PointerDraggable({
    required super.child,
    required super.feedback,
    super.data,
    super.dragAnchorStrategy,
  });

  @override
  MultiDragGestureRecognizer createRecognizer(GestureMultiDragStartCallback onStart) =>
      ImmediateMultiDragGestureRecognizer(
        supportedDevices: const {PointerDeviceKind.mouse, PointerDeviceKind.trackpad},
      )..onStart = onStart;
}

/// A folder that takes dropped items, highlighted while they hover over it. Items already in the
/// folder, and the folder itself, are refused.
class FolderDropTarget extends StatelessWidget {
  const FolderDropTarget({
    super.key,
    required this.folderId,
    required this.onDrop,
    required this.child,
  });

  final String folderId;
  final void Function(List<SfmNode> nodes, String folderId) onDrop;
  final Widget child;

  @override
  Widget build(BuildContext context) => DragTarget<List<SfmNode>>(
    onWillAcceptWithDetails: (details) =>
        details.data.any((n) => n.id != folderId && n.parentId != folderId),
    onAcceptWithDetails: (details) => onDrop(details.data, folderId),
    builder: (context, candidates, rejected) => candidates.isEmpty
        ? child
        : DecoratedBox(
            decoration: BoxDecoration(
              color: Theme.of(context).colorScheme.primaryContainer,
              borderRadius: BorderRadius.circular(SfmTokens.radiusMedium),
            ),
            child: child,
          ),
  );
}

class _DragFeedback extends StatelessWidget {
  const _DragFeedback({required this.nodes});

  final List<SfmNode> nodes;

  @override
  Widget build(BuildContext context) {
    final one = nodes.length == 1 ? nodes.single : null;
    return Material(
      elevation: 6,
      color: Theme.of(context).colorScheme.surfaceContainerHigh,
      borderRadius: BorderRadius.circular(SfmTokens.radiusMedium),
      child: Padding(
        padding: const EdgeInsets.symmetric(
          horizontal: SfmTokens.space3,
          vertical: SfmTokens.space2,
        ),
        child: Row(
          mainAxisSize: MainAxisSize.min,
          children: [
            Icon(
              one?.isFolder ?? false ? Icons.folder_outlined : Icons.insert_drive_file_outlined,
              size: 18,
            ),
            const SizedBox(width: SfmTokens.space2),
            Text(one?.name ?? SfmLocalizations.of(context).selectedCount(nodes.length)),
          ],
        ),
      ),
    );
  }
}
