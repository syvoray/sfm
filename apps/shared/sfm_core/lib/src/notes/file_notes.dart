// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:sfm_api/sfm_api.dart';

import '../../providers.dart';
import '../ai_models.dart';

/// The notes of one file, refreshed on note.updated for that file and on
/// SfmServerEvent.reconnected.
class FileNotesController extends AsyncNotifier<List<SfmNote>> {
  FileNotesController(this.fileId);

  final String fileId;

  @override
  Future<List<SfmNote>> build() async {
    final notes = ref.watch(notesRepositoryProvider);
    ref.listen(eventStreamProvider, (_, next) {
      if (next case AsyncData(:final value)
          when (value.type == 'note.updated' && value.data['node_id'] == fileId) ||
              value.type == SfmServerEvent.reconnected) {
        unawaited(refresh());
      }
    });
    return notes.list(fileId);
  }

  /// The list again, in place of the one shown (no loading in between); a failure keeps what is
  /// shown.
  Future<void> refresh() async {
    try {
      final notes = await ref.read(notesRepositoryProvider).list(fileId);
      if (ref.mounted) {
        state = AsyncData(notes);
      }
    } on SfmApiException {
      // Offline or refused: what is shown stays until the next change.
    }
  }
}
