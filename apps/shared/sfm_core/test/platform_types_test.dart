// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_core/platform.dart';
import 'package:sfm_core/testing.dart';

void main() {
  final modified = DateTime.utc(2023, 5, 1, 12);

  test('platform types compare by value', () {
    expect(
      PickedFile(path: '/a', name: 'a', size: 1, modified: modified),
      PickedFile(path: '/a', name: 'a', size: 1, modified: modified.toLocal()),
    );
    expect(
      PickedFolder(
        path: '/d',
        name: 'd',
        skipped: 1,
        entries: [
          PickedFolderEntry(relativePath: 'x', isDirectory: true, size: 0, modified: modified),
        ],
      ),
      PickedFolder(
        path: '/d',
        name: 'd',
        skipped: 1,
        entries: [
          PickedFolderEntry(relativePath: 'x', isDirectory: true, size: 0, modified: modified),
        ],
      ),
    );
    expect(
      const TransferUpdate(
        taskId: 't',
        state: TransferState.completed,
        bytesDone: 5,
        bytesTotal: 5,
        fileId: 'n1',
      ),
      isNot(
        const TransferUpdate(
          taskId: 't',
          state: TransferState.completed,
          bytesDone: 5,
          bytesTotal: 5,
        ),
      ),
    );
    String describe(IncomingShare s) => switch (s) {
      IncomingFile(:final file) => 'file ${file.name}',
      IncomingFolder(:final folder) => 'folder ${folder.name}',
      IncomingText(:final text) => 'text $text',
    };
    expect(describe(const IncomingText('see page 3')), 'text see page 3');
  });

  test('platforms without background transfers refuse to enqueue', () async {
    const transfers = UnsupportedBackgroundTransfers();
    expect(
      () => transfers.enqueueUpload(
        UploadTask(
          id: 'u',
          localPath: '/a',
          uploadUrl: Uri.parse('http://x/u'),
          size: 1,
          offset: 0,
          displayName: 'a',
        ),
      ),
      throwsUnsupportedError,
    );
    expect(await transfers.updates.isEmpty, isTrue);
    expect(await transfers.updates.isEmpty, isTrue); // any number of listeners
  });

  test('the fake platform hands out scripted picks and records calls', () async {
    final fake = FakePlatformServices()
      ..pickFilesResults.add([PickedFile(path: '/a', name: 'a', size: 1, modified: modified)]);
    expect((await fake.pickFiles()).single.name, 'a');
    expect(await fake.pickFiles(), isEmpty);
    await fake.openWith('/tmp/a.pdf');
    expect(fake.openedWith, ['/tmp/a.pdf']);
    final shared = fake.incomingShares.first;
    fake.share([const IncomingText('hello')]);
    expect(await shared, [const IncomingText('hello')]);
    final update = fake.backgroundTransfers.updates.first;
    fake.backgroundTransfers.emit(
      const TransferUpdate(taskId: 't', state: TransferState.running, bytesDone: 1, bytesTotal: 2),
    );
    expect((await update).bytesDone, 1);
  });
}
