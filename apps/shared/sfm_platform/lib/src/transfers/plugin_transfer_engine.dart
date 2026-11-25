// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:io';

// Always with the prefix: the plugin has its own UploadTask and DownloadTask.
import 'package:background_downloader/background_downloader.dart' as bd;
import 'package:flutter/foundation.dart' show visibleForTesting;
import 'package:path/path.dart' as p;

import 'transfer_engine.dart';

/// An upload's attempts but its last: a progress notification only, since one attempt's end is
/// not the upload's (and a failed attempt is retried).
const uploadGroup = 'sfm-uploads';

/// The attempt that sends an upload's last bytes: its end is the upload's.
const lastUploadGroup = 'sfm-uploads-last';
const downloadGroup = 'sfm-downloads';

/// Texts of the notifications the plugin shows while it works; each may hold the token
/// {displayName}.
class TransferTexts {
  const TransferTexts({
    required this.uploading,
    required this.downloading,
    required this.finished,
    required this.failed,
  });

  final String uploading;
  final String downloading;
  final String finished;
  final String failed;
}

/// background_downloader, which goes on with a transfer while the app is suspended (Android and
/// iOS) and tells, on start, what happened while it was not running.
class PluginTransferEngine implements TransferEngine {
  /// Nothing of the plugin here: its singleton registers platform channels when it is made, which
  /// may only happen once runSfm has initialized the binding.
  PluginTransferEngine({required this._texts});

  final TransferTexts _texts;
  final _events = StreamController<EngineEvent>.broadcast();
  Future<void>? _started;

  @override
  Future<void> start() => _started ??= _start();

  Future<void> _start() async {
    final downloader = bd.FileDownloader();
    await downloader.configure(
      androidConfig: [(bd.Config.runInForeground, true)],
      iOSConfig: [(bd.Config.resourceTimeout, const Duration(days: 7))],
    );
    downloader
      ..configureNotificationForGroup(
        uploadGroup,
        running: bd.TaskNotification(_texts.uploading, ''),
        progressBar: true,
      )
      ..configureNotificationForGroup(
        lastUploadGroup,
        running: bd.TaskNotification(_texts.uploading, ''),
        complete: bd.TaskNotification(_texts.finished, ''),
        progressBar: true,
      )
      ..configureNotificationForGroup(
        downloadGroup,
        running: bd.TaskNotification(_texts.downloading, ''),
        complete: bd.TaskNotification(_texts.finished, ''),
        error: bd.TaskNotification(_texts.failed, ''),
        progressBar: true,
      );
    downloader.updates.listen((update) {
      if (engineEventFor(update) case final event?) {
        _events.add(event);
      }
    });
    // Reschedules killed tasks and delivers what happened while the app was closed.
    await downloader.start(autoCleanDatabase: true);
  }

  @override
  Future<bool> enqueueUpload(EngineUpload upload) async {
    await start();
    return bd.FileDownloader().enqueue(uploadTaskFor(upload));
  }

  @override
  Future<bool> enqueueDownload(EngineDownload download) async {
    await start();
    return bd.FileDownloader().enqueue(downloadTaskFor(download));
  }

  @override
  Future<bool> cancel(String taskId) async {
    await start();
    return bd.FileDownloader().cancelTaskWithId(taskId);
  }

  @override
  Future<List<EngineTask>> liveTasks() async {
    await start();
    return [
      for (final task in await bd.FileDownloader().allTasks(allGroups: true))
        EngineTask(task.taskId, task.metaData),
    ];
  }

  @override
  Stream<EngineEvent> get events => _events.stream;
}

/// One PATCH with the file as its binary body; the plugin never retries it (the server answers
/// 409 to an old offset), ResumableTransfers does.
@visibleForTesting
bd.UploadTask uploadTaskFor(EngineUpload upload) => bd.UploadTask.fromFile(
  file: File(upload.filePath),
  taskId: upload.taskId,
  url: upload.url.toString(),
  headers: upload.headers,
  httpRequestMethod: 'PATCH',
  post: 'binary',
  mimeType: upload.contentType,
  group: upload.last ? lastUploadGroup : uploadGroup,
  updates: bd.Updates.statusAndProgress,
  retries: 0,
  priority: 0,
  displayName: upload.displayName,
  metaData: upload.metaData,
);

@visibleForTesting
bd.DownloadTask downloadTaskFor(EngineDownload download) => bd.DownloadTask(
  taskId: download.taskId,
  url: download.url.toString(),
  baseDirectory: bd.BaseDirectory.root,
  directory: p.dirname(download.destinationPath),
  filename: p.basename(download.destinationPath),
  group: downloadGroup,
  updates: bd.Updates.statusAndProgress,
  retries: 3,
  allowPause: true,
  priority: 0,
  displayName: download.displayName,
  metaData: download.metaData,
);

/// Null for the plugin's final progress markers (negative fractions).
@visibleForTesting
EngineEvent? engineEventFor(bd.TaskUpdate update) => switch (update) {
  bd.TaskStatusUpdate(
    :final task,
    :final status,
    :final exception,
    :final responseHeaders,
    :final responseStatusCode,
  ) =>
    EngineStatus(
      task.taskId,
      task.metaData,
      state: EngineState.values.byName(status.name),
      httpStatus:
          responseStatusCode ??
          (exception is bd.TaskHttpException ? exception.httpResponseCode : null),
      headers: {
        for (final MapEntry(:key, :value) in (responseHeaders ?? const {}).entries)
          key.toLowerCase(): value,
      },
    ),
  bd.TaskProgressUpdate(:final task, :final progress, :final expectedFileSize) =>
    progress < 0
        ? null
        : EngineProgress(
            task.taskId,
            task.metaData,
            fraction: progress,
            expectedBytes: expectedFileSize,
          ),
};
