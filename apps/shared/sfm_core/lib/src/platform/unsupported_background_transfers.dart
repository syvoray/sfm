// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import '../../platform.dart';

/// For platforms whose transfers run in the app (capabilities.backgroundTransfers is false).
class UnsupportedBackgroundTransfers implements BackgroundTransfers {
  const UnsupportedBackgroundTransfers();

  @override
  Future<void> enqueueUpload(UploadTask task) =>
      throw UnsupportedError('this platform runs transfers in the app');

  @override
  Future<void> enqueueDownload(DownloadTask task) =>
      throw UnsupportedError('this platform runs transfers in the app');

  @override
  Stream<TransferUpdate> get updates => const Stream.empty();

  @override
  Future<void> cancel(String taskId) async {}
}
