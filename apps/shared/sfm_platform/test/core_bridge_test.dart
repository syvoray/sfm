// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_core/platform.dart';
import 'package:sfm_platform/sfm_platform.dart';
import 'package:sfm_platform/src/core_bridge.dart';

void main() {
  final modified = DateTime.utc(2023, 5, 1, 12);
  final scan = FolderScan(
    path: '/data/Docs',
    name: 'Docs',
    skipped: 2,
    entries: [
      FolderEntry(relativePath: '2023', isDirectory: true, size: 0, modified: modified),
      FolderEntry(
        relativePath: '2023/contract.pdf',
        isDirectory: false,
        size: 5,
        modified: modified,
      ),
    ],
  );
  final file = LocalFile(
    path: '/data/a.pdf',
    name: 'a.pdf',
    size: 5,
    modified: modified,
    mimeType: 'application/pdf',
  );

  test('a local file round-trips through PickedFile', () {
    expect(localFileOf(toPickedFile(file)), file);
    // A copy the platform made for the pick is deleted once its upload ends (P08).
    expect(
      (toPickedFile(file).temporary, toPickedFile(file, temporary: true).temporary),
      (false, true),
    );
  });

  test('a folder scan round-trips through PickedFolder', () {
    expect(folderScanOf(toPickedFolder(scan)), scan);
  });

  test('every share item kind round-trips through IncomingShare', () {
    for (final item in <ShareItem>[
      ShareFile(file),
      ShareFolder(scan),
      const ShareText('see page 3'),
    ]) {
      expect(shareItemOf(toIncomingShare(item)), item);
    }
  });

  test('upload and download tasks keep every field', () {
    final url = Uri.parse('https://sfm.example/v1/uploads/abc');
    expect(
      uploadJobFrom(
        UploadTask(
          id: 'u1',
          localPath: '/data/a.bin',
          uploadUrl: url,
          size: 100,
          offset: 40,
          displayName: 'a.bin',
        ),
      ),
      UploadJob(
        id: 'u1',
        localPath: '/data/a.bin',
        uploadUrl: url,
        size: 100,
        offset: 40,
        displayName: 'a.bin',
      ),
    );
    final content = Uri.parse('https://sfm.example/v1/files/n1/content?t=abc');
    expect(
      downloadJobFrom(
        DownloadTask(id: 'd1', url: content, destinationPath: '/data/a.bin', displayName: 'a.bin'),
      ),
      DownloadJob(id: 'd1', url: content, destinationPath: '/data/a.bin', displayName: 'a.bin'),
    );
    final job = DownloadJob(
      id: 'd2',
      url: content,
      destinationPath: '/data/b.bin',
      displayName: 'b.bin',
    );
    expect(downloadJobFrom(toDownloadTask(job)), job);
  });

  test('every transfer phase round-trips through TransferUpdate', () {
    for (final phase in TransferPhase.values) {
      final progress = TransferProgress(
        id: 't1',
        phase: phase,
        bytesDone: 40,
        bytesTotal: 100,
        errorCode: phase == TransferPhase.failed ? 'upload_stalled' : null,
        fileId: phase == TransferPhase.completed ? 'node-1' : null,
      );
      expect(transferProgressOf(toTransferUpdate(progress)), progress);
    }
  });

  test('a notification keeps id, title and body', () {
    expect(
      notificationFrom(const SfmNotification(id: 'n1', title: 'Upload finished', body: 'a.pdf')),
      const NotificationRequest(id: 'n1', title: 'Upload finished', body: 'a.pdf'),
    );
  });
}
