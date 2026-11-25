// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:path/path.dart' as p;
import 'package:sfm_core/platform.dart';

import 'core_bridge.dart';
import 'models.dart';

/// Downloads [url] through services.backgroundTransfers into [destinationPath] and returns the
/// final update (completed, failed or canceled). Used by the launch smoke test (Task 14).
Future<TransferProgress> smokeDownload(
  PlatformServices services, {
  required Uri url,
  required String destinationPath,
  Duration timeout = const Duration(minutes: 2),
}) async {
  final id = 'smoke-${DateTime.now().microsecondsSinceEpoch}';
  final transfers = services.backgroundTransfers;
  // Listened to before the download is enqueued, so that no update is missed.
  final last = transfers.updates
      .map(transferProgressOf)
      .firstWhere(
        (progress) =>
            progress.id == id &&
            const {
              TransferPhase.completed,
              TransferPhase.failed,
              TransferPhase.canceled,
            }.contains(progress.phase),
      )
      .timeout(timeout);
  await transfers.enqueueDownload(
    toDownloadTask(
      DownloadJob(
        id: id,
        url: url,
        destinationPath: destinationPath,
        displayName: p.basename(destinationPath),
      ),
    ),
  );
  return last;
}
