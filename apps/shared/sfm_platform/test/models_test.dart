// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_platform/sfm_platform.dart';

/// [base] equals [same] (same hash too), and differs from every one of [others].
void expectValue(Object base, Object same, List<Object> others) {
  expect(base, same);
  expect(base.hashCode, same.hashCode);
  for (final other in others) {
    expect(base, isNot(other), reason: '$other');
  }
}

void main() {
  final utc = DateTime.utc(2023, 5, 1, 12);
  final local = utc.toLocal(); // the same instant
  final later = utc.add(const Duration(seconds: 1));

  test('a local file is equal by every field, its date by instant', () {
    LocalFile file({
      String path = '/a',
      String name = 'a',
      int size = 1,
      DateTime? modified,
      String? mime = 'text/plain',
    }) => LocalFile(path: path, name: name, size: size, modified: modified ?? utc, mimeType: mime);
    expectValue(file(), file(modified: local), [
      file(path: '/b'),
      file(name: 'b'),
      file(size: 2),
      file(modified: later),
      file(mime: null),
    ]);
  });

  test('folder entries and scans are equal by every field', () {
    FolderEntry entry({String path = 'a', bool dir = false, int size = 1, DateTime? modified}) =>
        FolderEntry(relativePath: path, isDirectory: dir, size: size, modified: modified ?? utc);
    expectValue(entry(), entry(modified: local), [
      entry(path: 'b'),
      entry(dir: true),
      entry(size: 2),
      entry(modified: later),
    ]);
    FolderScan scan({
      String path = '/d',
      String name = 'd',
      List<FolderEntry>? entries,
      int skipped = 0,
    }) => FolderScan(path: path, name: name, entries: entries ?? [entry()], skipped: skipped);
    expectValue(scan(), scan(entries: [entry(modified: local)]), [
      scan(path: '/e'),
      scan(name: 'e'),
      scan(entries: []),
      scan(entries: [entry(), entry()]),
      scan(entries: [entry(size: 2)]),
      scan(skipped: 1),
    ]);
  });

  test('share items are equal by kind and content', () {
    final file = LocalFile(path: '/a', name: 'a', size: 1, modified: utc);
    final scan = FolderScan(path: '/d', name: 'd', entries: const [], skipped: 0);
    expectValue(ShareFile(file), ShareFile(file), [
      ShareFile(LocalFile(path: '/b', name: 'a', size: 1, modified: utc)),
      ShareFolder(scan),
      const ShareText('a'),
    ]);
    expectValue(ShareFolder(scan), ShareFolder(scan), [
      ShareFolder(FolderScan(path: '/e', name: 'd', entries: const [], skipped: 0)),
      ShareFile(file),
    ]);
    expectValue(const ShareText('a'), const ShareText('a'), [
      const ShareText('b'),
      ShareFile(file),
    ]);
  });

  test('jobs are equal by every field, and never write out their URLs', () {
    final url = Uri.parse('https://sfm.example/v1/uploads/secret');
    UploadJob upload({
      String id = 'u',
      String path = '/a',
      Uri? uploadUrl,
      int size = 10,
      int offset = 0,
      String name = 'a',
    }) => UploadJob(
      id: id,
      localPath: path,
      uploadUrl: uploadUrl ?? url,
      size: size,
      offset: offset,
      displayName: name,
    );
    expectValue(upload(), upload(), [
      upload(id: 'v'),
      upload(path: '/b'),
      upload(uploadUrl: Uri.parse('https://sfm.example/v1/uploads/other')),
      upload(size: 11),
      upload(offset: 1),
      upload(name: 'b'),
    ]);
    expect(upload().toString(), isNot(contains('secret')));
    final content = Uri.parse('https://sfm.example/v1/files/n1/content?t=secret');
    DownloadJob download({String id = 'd', Uri? url, String path = '/a', String name = 'a'}) =>
        DownloadJob(id: id, url: url ?? content, destinationPath: path, displayName: name);
    expectValue(download(), download(), [
      download(id: 'e'),
      download(url: Uri.parse('https://sfm.example/v1/files/n2/content?t=x')),
      download(path: '/b'),
      download(name: 'b'),
    ]);
    expect(download().toString(), isNot(contains('secret')));
  });

  test('progress and notifications are equal by every field', () {
    TransferProgress progress({
      String id = 't',
      TransferPhase phase = TransferPhase.running,
      int done = 1,
      int total = 2,
      String? error,
      String? fileId,
    }) => TransferProgress(
      id: id,
      phase: phase,
      bytesDone: done,
      bytesTotal: total,
      errorCode: error,
      fileId: fileId,
    );
    expectValue(progress(), progress(), [
      progress(id: 'u'),
      progress(phase: TransferPhase.queued),
      progress(done: 0),
      progress(total: -1),
      progress(error: 'upload_stalled'),
      progress(fileId: 'n1'),
    ]);
    expectValue(
      const NotificationRequest(id: 'n', title: 't', body: 'b'),
      const NotificationRequest(id: 'n', title: 't', body: 'b'),
      const [
        NotificationRequest(id: 'm', title: 't', body: 'b'),
        NotificationRequest(id: 'n', title: 'u', body: 'b'),
        NotificationRequest(id: 'n', title: 't', body: 'c'),
      ],
    );
  });
}
