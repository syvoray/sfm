// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:sfm_core/platform.dart';

import 'core_bridge.dart';
import 'local_notifier.dart';
import 'transfers/resumable_transfers.dart';

/// The contract's BackgroundTransfers over ResumableTransfers. Starts the engine on first use and
/// asks for notification permission before the first transfer (Android 13+ needs it to show the
/// plugin's progress notification, without which long uploads are cut after 9 minutes, and then
/// resumed from the server's offset).
class CoreBackgroundTransfers implements BackgroundTransfers {
  CoreBackgroundTransfers(
    this._transfers,
    this._notifier, {
    this._permissionWait = const Duration(seconds: 10),
  });

  final ResumableTransfers _transfers;
  final LocalNotifier _notifier;

  /// How long the first transfer waits for the answer to the notification prompt. A prompt
  /// nobody answers (the macOS banner, an automated test) must not hold the transfers back; the
  /// answer still counts for the notifications that come later.
  final Duration _permissionWait;
  Future<void>? _ready;

  Future<void> _prepare() => _ready ??= _readyNow();

  Future<void> _readyNow() async {
    await _notifier.ensurePermission().timeout(_permissionWait, onTimeout: () => false);
    await _transfers.start();
  }

  @override
  Future<void> enqueueUpload(UploadTask task) async {
    await _prepare();
    await _transfers.enqueueUpload(uploadJobFrom(task));
  }

  @override
  Future<void> enqueueDownload(DownloadTask task) async {
    await _prepare();
    await _transfers.enqueueDownload(downloadJobFrom(task));
  }

  /// The first listen starts the engine, which then tells what happened while the app was closed.
  @override
  Stream<TransferUpdate> get updates {
    unawaited(_transfers.start());
    return _transfers.updates.map(toTransferUpdate);
  }

  @override
  Future<void> cancel(String taskId) => _transfers.cancel(taskId);
}
