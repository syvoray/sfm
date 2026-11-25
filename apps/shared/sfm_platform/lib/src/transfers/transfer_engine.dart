// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// What the transfer plugin is asked to do, free of the plugin's types.

/// One upload attempt: a single request of [url] with [filePath], or the range of it that the
/// Range header names, as its body.
class EngineUpload {
  const EngineUpload({
    required this.taskId,
    required this.filePath,
    required this.url,
    required this.headers,
    required this.contentType,
    required this.displayName,
    required this.metaData,
    this.last = true,
  });

  final String taskId;
  final String filePath;
  final Uri url;
  final Map<String, String> headers;
  final String contentType;
  final String displayName;

  /// Travels with the task, so that an event delivered after a restart can still be read.
  final String metaData;

  /// Whether this attempt sends the file's last bytes: only its end is worth a notification.
  final bool last;
}

class EngineDownload {
  const EngineDownload({
    required this.taskId,
    required this.url,
    required this.destinationPath,
    required this.displayName,
    required this.metaData,
  });

  final String taskId;
  final Uri url;
  final String destinationPath;
  final String displayName;
  final String metaData;
}

enum EngineState { enqueued, running, paused, waitingToRetry, complete, failed, notFound, canceled }

sealed class EngineEvent {
  const EngineEvent(this.taskId, this.metaData);

  final String taskId;
  final String metaData;
}

final class EngineProgress extends EngineEvent {
  const EngineProgress(
    super.taskId,
    super.metaData, {
    required this.fraction,
    required this.expectedBytes,
  });

  final double fraction; // 0..1

  /// The size the plugin measures progress against; -1 when unknown.
  final int expectedBytes;
}

final class EngineStatus extends EngineEvent {
  const EngineStatus(
    super.taskId,
    super.metaData, {
    required this.state,
    this.httpStatus,
    this.headers = const {},
  });

  final EngineState state;
  final int? httpStatus;
  final Map<String, String> headers; // lower-case names
}

/// A task the engine still holds: enqueued, running, paused or waiting to retry.
class EngineTask {
  const EngineTask(this.taskId, this.metaData);

  final String taskId;
  final String metaData;
}

abstract interface class TransferEngine {
  /// Configures the engine and replays what happened while the app was not running.
  Future<void> start();

  Future<bool> enqueueUpload(EngineUpload upload);

  Future<bool> enqueueDownload(EngineDownload download);

  Future<bool> cancel(String taskId);

  /// Every task the engine still holds, including those of a process that ran before this one.
  Future<List<EngineTask>> liveTasks();

  Stream<EngineEvent> get events;
}
