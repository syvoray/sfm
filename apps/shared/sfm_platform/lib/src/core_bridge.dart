// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// The only code of sfm_platform that knows the shape of sfm_core's types (contract §6.2): a change
// there is corrected here.

import 'package:sfm_core/platform.dart';

import 'models.dart';

/// [temporary] marks a copy the platform made for the pick (Android's picker), which the transfer
/// manager deletes once its upload ends.
PickedFile toPickedFile(LocalFile file, {bool temporary = false}) => PickedFile(
  path: file.path,
  name: file.name,
  size: file.size,
  modified: file.modified,
  mimeType: file.mimeType,
  temporary: temporary,
);

LocalFile localFileOf(PickedFile file) => LocalFile(
  path: file.path,
  name: file.name,
  size: file.size,
  modified: file.modified,
  mimeType: file.mimeType,
);

PickedFolder toPickedFolder(FolderScan scan) => PickedFolder(
  path: scan.path,
  name: scan.name,
  entries: [
    for (final entry in scan.entries)
      PickedFolderEntry(
        relativePath: entry.relativePath,
        isDirectory: entry.isDirectory,
        size: entry.size,
        modified: entry.modified,
      ),
  ],
  skipped: scan.skipped,
);

FolderScan folderScanOf(PickedFolder folder) => FolderScan(
  path: folder.path,
  name: folder.name,
  entries: [
    for (final entry in folder.entries)
      FolderEntry(
        relativePath: entry.relativePath,
        isDirectory: entry.isDirectory,
        size: entry.size,
        modified: entry.modified,
      ),
  ],
  skipped: folder.skipped,
);

/// A shared folder goes whole, as its scan.
/// [temporary]: the platform copied the shared files for the app (Android and iOS), so they are
/// deleted once uploaded.
IncomingShare toIncomingShare(ShareItem item, {bool temporary = false}) => switch (item) {
  ShareFile(:final file) => IncomingFile(toPickedFile(file, temporary: temporary)),
  ShareFolder(:final folder) => IncomingFolder(toPickedFolder(folder)),
  ShareText(:final text) => IncomingText(text),
};

ShareItem shareItemOf(IncomingShare share) => switch (share) {
  IncomingFile(:final file) => ShareFile(localFileOf(file)),
  IncomingFolder(:final folder) => ShareFolder(folderScanOf(folder)),
  IncomingText(:final text) => ShareText(text),
};

UploadJob uploadJobFrom(UploadTask task) => UploadJob(
  id: task.id,
  localPath: task.localPath,
  uploadUrl: task.uploadUrl,
  size: task.size,
  offset: task.offset,
  displayName: task.displayName,
);

DownloadJob downloadJobFrom(DownloadTask task) => DownloadJob(
  id: task.id,
  url: task.url,
  destinationPath: task.destinationPath,
  displayName: task.displayName,
);

/// For the launch smoke helper (Task 6).
DownloadTask toDownloadTask(DownloadJob job) => DownloadTask(
  id: job.id,
  url: job.url,
  destinationPath: job.destinationPath,
  displayName: job.displayName,
);

TransferUpdate toTransferUpdate(TransferProgress progress) => TransferUpdate(
  taskId: progress.id,
  state: switch (progress.phase) {
    TransferPhase.queued => TransferState.queued,
    TransferPhase.running => TransferState.running,
    TransferPhase.completed => TransferState.completed,
    TransferPhase.failed => TransferState.failed,
    TransferPhase.canceled => TransferState.canceled,
  },
  bytesDone: progress.bytesDone,
  bytesTotal: progress.bytesTotal,
  errorCode: progress.errorCode,
  fileId: progress.fileId,
);

TransferProgress transferProgressOf(TransferUpdate update) => TransferProgress(
  id: update.taskId,
  phase: switch (update.state) {
    TransferState.queued => TransferPhase.queued,
    TransferState.running => TransferPhase.running,
    TransferState.completed => TransferPhase.completed,
    TransferState.failed => TransferPhase.failed,
    TransferState.canceled => TransferPhase.canceled,
  },
  bytesDone: update.bytesDone,
  bytesTotal: update.bytesTotal,
  errorCode: update.errorCode,
  fileId: update.fileId,
);

NotificationRequest notificationFrom(SfmNotification notification) =>
    NotificationRequest(id: notification.id, title: notification.title, body: notification.body);
