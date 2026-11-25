// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';

import '../providers.dart';

/// The server's events that change what the lists show (contract §4.7): the media kind and the
/// pipeline's state change without a node.changed (P02B), and a reconnection may have missed any.
const _refreshing = {'node.changed', 'pipeline.progress', SfmServerEvent.reconnected};

/// Keeps the lists current: 300 ms after the last of the server's events it drops what the lists
/// show; when an upload ends, the children of its folder at once.
class LiveRefresh extends ConsumerStatefulWidget {
  const LiveRefresh({super.key, required this.child});

  final Widget child;

  @override
  ConsumerState<LiveRefresh> createState() => _LiveRefreshState();
}

class _LiveRefreshState extends ConsumerState<LiveRefresh> {
  Timer? _quiet;

  @override
  void dispose() {
    _quiet?.cancel();
    super.dispose();
  }

  void _changed() {
    _quiet?.cancel();
    _quiet = Timer(const Duration(milliseconds: 300), () {
      ref
        ..invalidate(childrenProvider)
        ..invalidate(nodeProvider)
        ..invalidate(fileProvider)
        ..invalidate(filesListProvider)
        ..invalidate(trashProvider);
    });
  }

  void _transfersChanged(List<Transfer> before, List<Transfer> now) {
    final done = {
      for (final t in before)
        if (t.status == TransferStatus.completed) t.id,
    };
    for (final t in now) {
      final folder = t.parentId;
      if (t.kind == TransferKind.upload &&
          t.status == TransferStatus.completed &&
          !done.contains(t.id) &&
          folder != null) {
        for (final sort in SfmNodeSort.values) {
          ref.invalidate(childrenProvider(ChildrenQuery(folder, sort: sort)));
        }
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    ref
      ..listen(eventStreamProvider, (_, next) {
        if (next case AsyncData(:final value) when _refreshing.contains(value.type)) {
          _changed();
        }
      })
      ..listen(
        transfersProvider,
        (previous, next) => _transfersChanged(previous?.value ?? const [], next.value ?? const []),
      );
    return widget.child;
  }
}
