// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:background_downloader/background_downloader.dart' as bd;
import 'package:flutter_test/flutter_test.dart';
import 'package:path/path.dart' as p;
import 'package:sfm_platform/sfm_platform.dart';
import 'package:sfm_platform/src/transfers/plugin_transfer_engine.dart';

void main() {
  final file = p.join(Directory.systemTemp.path, 'a.bin');
  final upload = EngineUpload(
    taskId: 'u1.1',
    filePath: file,
    url: Uri.parse('https://sfm.example/v1/uploads/abc'),
    headers: const {'Tus-Resumable': '1.0.0', 'Upload-Offset': '40', 'Range': 'bytes=40-'},
    contentType: 'application/offset+octet-stream',
    displayName: 'a.bin',
    metaData: '{"v":1}',
  );

  test('uploads become binary PATCH tasks without plugin retries', () async {
    final task = uploadTaskFor(upload);
    expect(task.taskId, 'u1.1');
    expect(task.url, 'https://sfm.example/v1/uploads/abc');
    expect(task.httpRequestMethod, 'PATCH');
    expect(task.post, 'binary');
    expect(task.mimeType, 'application/offset+octet-stream');
    expect(task.headers, {'Tus-Resumable': '1.0.0', 'Upload-Offset': '40', 'Range': 'bytes=40-'});
    expect(task.retries, 0);
    expect(task.priority, 0);
    // The attempt with the last bytes: its end is the upload's, worth a notification.
    expect(task.group, lastUploadGroup);
    expect(task.updates, bd.Updates.statusAndProgress);
    expect(task.baseDirectory, bd.BaseDirectory.root);
    // The plugin keeps the directory without its leading separator and rebuilds the path.
    expect(await task.filePath(), file);
    expect(task.displayName, 'a.bin');
    expect(task.metaData, '{"v":1}');
  });

  test('an attempt before the last one notifies its progress only', () {
    final middle = EngineUpload(
      taskId: 'u1.1.1',
      filePath: file,
      url: Uri.parse('https://sfm.example/v1/uploads/abc'),
      headers: const {'Tus-Resumable': '1.0.0', 'Upload-Offset': '0', 'Range': 'bytes=0-39'},
      contentType: 'application/offset+octet-stream',
      displayName: 'a.bin',
      metaData: '{"v":1}',
      last: false,
    );
    expect(uploadTaskFor(middle).group, uploadGroup);
  });

  test('downloads may pause and retry three times', () async {
    final task = downloadTaskFor(
      EngineDownload(
        taskId: 'd1',
        url: Uri.parse('https://sfm.example/c?t=x'),
        destinationPath: file,
        displayName: 'a.bin',
        metaData: 'm',
      ),
    );
    expect(task.allowPause, isTrue);
    expect(task.retries, 3);
    expect(task.priority, 0);
    expect(task.group, downloadGroup);
    expect(task.baseDirectory, bd.BaseDirectory.root);
    // The plugin keeps the directory without its leading separator and rebuilds the path.
    expect(await task.filePath(), file);
  });

  test('status updates keep the HTTP status and lower-case headers', () {
    final task = uploadTaskFor(upload);
    final event = engineEventFor(
      bd.TaskStatusUpdate(task, bd.TaskStatus.complete, null, '', const {
        'Sfm-File-Id': 'node-1',
      }, 204),
    );
    expect(event, isA<EngineStatus>());
    final status = event! as EngineStatus;
    expect(
      (status.taskId, status.metaData, status.state, status.httpStatus),
      ('u1.1', '{"v":1}', EngineState.complete, 204),
    );
    expect(status.headers, {'sfm-file-id': 'node-1'});
  });

  test('a failure keeps the status code of the HTTP exception', () {
    final event = engineEventFor(
      bd.TaskStatusUpdate(
        uploadTaskFor(upload),
        bd.TaskStatus.failed,
        bd.TaskHttpException('conflict', 409),
      ),
    );
    expect((event! as EngineStatus).httpStatus, 409);
    expect((event as EngineStatus).state, EngineState.failed);
  });

  test('progress carries the fraction and the size; final markers are dropped', () {
    final task = uploadTaskFor(upload);
    final progress = engineEventFor(bd.TaskProgressUpdate(task, 0.5, 100))! as EngineProgress;
    expect((progress.fraction, progress.expectedBytes), (0.5, 100));
    expect(engineEventFor(bd.TaskProgressUpdate(task, -1.0)), isNull);
  });
}
