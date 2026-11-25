// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_platform/sfm_platform.dart';
import 'package:sfm_platform/testing.dart';

void main() {
  late FakeTransferEngine engine;
  late FakeOffsetProbe probe;
  late ResumableTransfers transfers;
  late List<TransferProgress> updates;
  final url = Uri.parse('https://sfm.example/v1/uploads/abc');
  final content = Uri.parse('https://sfm.example/v1/files/n1/content?t=abc');

  UploadJob job({int size = 100, int offset = 0}) => UploadJob(
    id: 'u1',
    localPath: '/data/a.bin',
    uploadUrl: url,
    size: size,
    offset: offset,
    displayName: 'a.bin',
  );

  void failLast({EngineState state = EngineState.failed, int? httpStatus}) {
    final last = engine.uploads.last;
    engine.emit(EngineStatus(last.taskId, last.metaData, state: state, httpStatus: httpStatus));
  }

  setUp(() {
    engine = FakeTransferEngine();
    probe = FakeOffsetProbe();
    transfers = ResumableTransfers(engine: engine, probe: probe, backoff: (_) => Duration.zero);
    updates = [];
    transfers.updates.listen(updates.add);
  });

  test('upload request carries the tus headers and no Authorization', () async {
    await transfers.enqueueUpload(job());
    final upload = engine.uploads.single;
    expect(engine.started, 1);
    expect(upload.url, url);
    expect(upload.filePath, '/data/a.bin');
    expect(upload.displayName, 'a.bin');
    expect(upload.contentType, 'application/offset+octet-stream');
    // The whole file in one attempt: no Range, which on iOS would copy it first.
    expect(upload.headers, {'Tus-Resumable': '1.0.0', 'Upload-Offset': '0'});
    expect(upload.last, isTrue);
    expect(upload.headers.keys.map((k) => k.toLowerCase()), isNot(contains('authorization')));
    expect(
      updates.single,
      const TransferProgress(id: 'u1', phase: TransferPhase.queued, bytesDone: 0, bytesTotal: 100),
    );
  });

  test('a failed PATCH resumes from the offset the server reports', () async {
    await transfers.enqueueUpload(job());
    probe.offsets.add(const TusOffsetKnown(40));
    failLast(httpStatus: 409);
    await settle();
    expect(probe.probed, [url]);
    expect(engine.uploads, hasLength(2));
    expect(engine.uploads.last.headers, {
      'Tus-Resumable': '1.0.0',
      'Upload-Offset': '40',
      'Range': 'bytes=40-99',
    });
    expect(engine.uploads.last.taskId, isNot(engine.uploads.first.taskId));
    expect(updates.map((u) => u.phase), isNot(contains(TransferPhase.failed)));
  });

  test('gives up after five attempts without progress and reports upload_stalled', () async {
    await transfers.enqueueUpload(job());
    for (var i = 0; i < 6; i++) {
      probe.offsets.add(const TusOffsetKnown(40));
      failLast();
      await settle();
    }
    // Attempt 1 moves the server from 0 to 40; attempts 2 to 6 never move it.
    expect(engine.uploads, hasLength(6));
    expect(
      updates.last,
      const TransferProgress(
        id: 'u1',
        phase: TransferPhase.failed,
        bytesDone: 40,
        bytesTotal: 100,
        errorCode: 'upload_stalled',
      ),
    );
  });

  test('a server offset equal to the size finishes the upload without another PATCH', () async {
    await transfers.enqueueUpload(job());
    probe.offsets.add(const TusOffsetKnown(100));
    probe.finishes.add('node-1');
    failLast();
    await settle();
    expect(engine.uploads, hasLength(1));
    expect(probe.finished, [(url, 100)]);
    expect(
      updates.last,
      const TransferProgress(
        id: 'u1',
        phase: TransferPhase.completed,
        bytesDone: 100,
        bytesTotal: 100,
        fileId: 'node-1',
      ),
    );
  });

  test('a completed PATCH reports the file id from Sfm-File-Id', () async {
    await transfers.enqueueUpload(job());
    final upload = engine.uploads.single;
    engine.emit(
      EngineStatus(
        upload.taskId,
        upload.metaData,
        state: EngineState.complete,
        httpStatus: 204,
        headers: {'sfm-file-id': 'node-9', 'upload-offset': '100'},
      ),
    );
    await settle();
    expect(probe.probed, isEmpty);
    expect(
      updates.last,
      const TransferProgress(
        id: 'u1',
        phase: TransferPhase.completed,
        bytesDone: 100,
        bytesTotal: 100,
        fileId: 'node-9',
      ),
    );
  });

  test('an upload the server no longer knows fails with upload_gone', () async {
    await transfers.enqueueUpload(job());
    probe.offsets.add(const TusUploadGone());
    probe.finishes.add(null);
    failLast(state: EngineState.notFound, httpStatus: 404);
    await settle();
    expect(updates.last.phase, TransferPhase.failed);
    expect(updates.last.errorCode, 'upload_gone');
  });

  test('progress is reported in bytes of the whole file from the resumed offset', () async {
    await transfers.enqueueUpload(job(offset: 40));
    final upload = engine.uploads.single;
    engine.emit(
      EngineProgress(upload.taskId, upload.metaData, fraction: 0.5, expectedBytes: 100),
    ); // desktop: share of the file
    engine.emit(
      EngineProgress(upload.taskId, upload.metaData, fraction: 0.5, expectedBytes: 60),
    ); // share of what is sent
    engine.emit(
      EngineProgress(upload.taskId, upload.metaData, fraction: 0.5, expectedBytes: -1),
    ); // size unknown
    await settle();
    expect(updates.where((u) => u.phase == TransferPhase.running).map((u) => u.bytesDone), [
      90,
      70,
      70,
    ]);
  });

  test('a failure delivered after a restart resumes from metaData alone', () async {
    final before = FakeTransferEngine();
    await ResumableTransfers(
      engine: before,
      probe: FakeOffsetProbe(),
      backoff: (_) => Duration.zero,
    ).enqueueUpload(
      UploadJob(
        id: 'u7',
        localPath: '/data/b.bin',
        uploadUrl: url,
        size: 50,
        offset: 10,
        displayName: 'b.bin',
      ),
    );
    final lost = before.uploads.single; // the app dies here; a new process gets the failure

    probe.offsets.add(const TusOffsetKnown(25));
    engine.emit(EngineStatus(lost.taskId, lost.metaData, state: EngineState.failed));
    await settle();

    expect(engine.uploads.single.filePath, '/data/b.bin');
    expect(engine.uploads.single.headers['Upload-Offset'], '25');
    expect(updates.last.id, 'u7');
  });

  test('cancel stops the job, says nothing, and later events are ignored', () async {
    await transfers.enqueueUpload(job());
    final upload = engine.uploads.single;
    await transfers.cancel('u1');
    expect(engine.cancelled, [upload.taskId]);
    // The caller owns the job's state: P08 marks it paused or canceled once cancel returns.
    expect(updates.map((u) => u.phase), [TransferPhase.queued]);
    engine
      ..emit(EngineStatus(upload.taskId, upload.metaData, state: EngineState.canceled))
      ..emit(EngineStatus(upload.taskId, upload.metaData, state: EngineState.failed));
    await settle();
    expect(probe.probed, isEmpty);
    expect(updates.map((u) => u.phase), [TransferPhase.queued]);
  });

  test('a zero-byte upload finishes without a PATCH', () async {
    probe.finishes.add('node-0');
    await transfers.enqueueUpload(job(size: 0));
    await settle();
    expect(engine.uploads, isEmpty);
    expect(
      updates.last,
      const TransferProgress(
        id: 'u1',
        phase: TransferPhase.completed,
        bytesDone: 0,
        bytesTotal: 0,
        fileId: 'node-0',
      ),
    );
  });

  test('a download reports progress and completion in bytes', () async {
    await transfers.enqueueDownload(
      DownloadJob(id: 'd1', url: content, destinationPath: '/data/a.bin', displayName: 'a.bin'),
    );
    final download = engine.downloads.single;
    expect(download.taskId, startsWith('d1.'));
    expect(download.url, content);
    engine.emit(
      EngineProgress(download.taskId, download.metaData, fraction: 0.25, expectedBytes: 400),
    );
    engine.emit(
      EngineStatus(
        download.taskId,
        download.metaData,
        state: EngineState.complete,
        httpStatus: 200,
      ),
    );
    await settle();
    expect(updates.skip(1).toList(), const [
      TransferProgress(id: 'd1', phase: TransferPhase.running, bytesDone: 100, bytesTotal: 400),
      TransferProgress(id: 'd1', phase: TransferPhase.completed, bytesDone: 400, bytesTotal: 400),
    ]);
  });

  test('an expired content URL reports download_unauthorized', () async {
    await transfers.enqueueDownload(
      DownloadJob(id: 'd1', url: content, destinationPath: '/data/a.bin', displayName: 'a.bin'),
    );
    engine.emit(
      EngineStatus(
        'd1',
        engine.downloads.single.metaData,
        state: EngineState.failed,
        httpStatus: 403,
      ),
    );
    await settle();
    expect(updates.last.errorCode, 'download_unauthorized');
  });

  test('an upload the engine refuses counts as an attempt without progress', () async {
    engine.accepts = false;
    probe.offsets.addAll(List.filled(5, const TusOffsetKnown(0)));
    await transfers.enqueueUpload(job());
    await settle();
    expect(engine.uploads, hasLength(5));
    expect(updates.last.errorCode, 'upload_stalled');
  });

  test('a download the engine refuses fails at once', () async {
    engine.accepts = false;
    await transfers.enqueueDownload(
      DownloadJob(id: 'd1', url: content, destinationPath: '/data/a.bin', displayName: 'a.bin'),
    );
    expect((updates.last.phase, updates.last.errorCode), (TransferPhase.failed, 'download_failed'));
  });

  test('a probe that does not answer is asked again after the wait', () async {
    await transfers.enqueueUpload(job());
    probe
      ..silentOffsets = 1
      ..offsets.add(const TusOffsetKnown(40));
    failLast();
    await settle();
    expect(probe.probed, [url, url]);
    expect(engine.uploads.last.headers['Upload-Offset'], '40');
  });

  test('a finish that does not answer is tried again', () async {
    await transfers.enqueueUpload(job());
    probe
      ..offsets.addAll(const [TusOffsetKnown(100), TusOffsetKnown(100)])
      ..silentFinishes = 1
      ..finishes.add('node-1');
    failLast();
    await settle();
    expect(probe.finished, [(url, 100), (url, 100)]);
    expect(updates.last.fileId, 'node-1');
  });

  test('events of other tasks are left alone', () async {
    for (final meta in [
      'not json',
      '[1]',
      '{"v":2,"id":"u1"}',
      '{"v":1,"id":"u1","kind":"upload"}',
    ]) {
      engine.emit(EngineStatus('x', meta, state: EngineState.failed));
    }
    await settle();
    expect(updates, isEmpty);
    expect(probe.probed, isEmpty);
  });

  test('a download the engine ends says why; a cancel nobody asked for is a failure', () async {
    await transfers.enqueueDownload(
      DownloadJob(id: 'd1', url: content, destinationPath: '/data/a.bin', displayName: 'a.bin'),
    );
    final task = engine.downloads.single;
    final meta = task.metaData;
    engine.emit(EngineStatus(task.taskId, meta, state: EngineState.notFound, httpStatus: 404));
    expect(updates.last.errorCode, 'not_found');
    engine.emit(EngineStatus(task.taskId, meta, state: EngineState.failed, httpStatus: 500));
    expect(updates.last.errorCode, 'download_failed');
    // The system's cancel (iOS after a force quit): a failure the user can retry.
    engine.emit(EngineStatus(task.taskId, meta, state: EngineState.canceled));
    expect((updates.last.phase, updates.last.errorCode), (TransferPhase.failed, 'download_failed'));
  });

  test('the wait grows from nothing after progress to 16 seconds', () {
    expect(
      [for (var stalls = 0; stalls <= 5; stalls++) defaultBackoff(stalls).inSeconds],
      [0, 2, 4, 8, 16, 16],
    );
  });

  test('a job enqueued from an offset says so, and progress stays within the file', () async {
    await transfers.enqueueUpload(job(offset: 40));
    expect(
      updates.single,
      const TransferProgress(id: 'u1', phase: TransferPhase.queued, bytesDone: 40, bytesTotal: 100),
    );
    final upload = engine.uploads.single;
    engine.emit(EngineProgress(upload.taskId, upload.metaData, fraction: 1, expectedBytes: 100));
    expect(updates.last.bytesDone, 100);
  });

  test('a completed PATCH without Sfm-File-Id is read as a failure', () async {
    await transfers.enqueueUpload(job());
    probe
      ..offsets.add(const TusOffsetKnown(100))
      ..finishes.add('node-3');
    final upload = engine.uploads.single;
    engine.emit(
      EngineStatus(upload.taskId, upload.metaData, state: EngineState.complete, httpStatus: 204),
    );
    await settle();
    expect(probe.probed, [url]);
    expect(updates.last.fileId, 'node-3');
  });

  test('a stalled upload fails at the offset the server reports last', () async {
    await transfers.enqueueUpload(job(offset: 40));
    for (final offset in [40, 40, 40, 40, 30]) {
      probe.offsets.add(TusOffsetKnown(offset));
      failLast();
      await settle();
    }
    expect((updates.last.errorCode, updates.last.bytesDone), ('upload_stalled', 30));
  });

  test('a job heard of only after a restart is canceled at its current attempt', () async {
    final before = FakeTransferEngine();
    await ResumableTransfers(
      engine: before,
      probe: FakeOffsetProbe(),
      backoff: (_) => Duration.zero,
    ).enqueueUpload(
      UploadJob(
        id: 'u7',
        localPath: '/data/b.bin',
        uploadUrl: url,
        size: 50,
        offset: 10,
        displayName: 'b.bin',
      ),
    );
    final lost = before.uploads.single;
    // The plugin still holds the attempt the previous process enqueued, and no event of it has
    // arrived in this one.
    engine.held[lost.taskId] = lost.metaData;
    await transfers.cancel('u7');
    expect(engine.cancelled, [lost.taskId]);
  });

  test('a job enqueued again (pause, resume) is heard, and its old enqueue is not', () async {
    await transfers.enqueueUpload(job());
    final old = engine.uploads.single;
    await transfers.cancel('u1'); // P08's pause
    await transfers.enqueueUpload(job(offset: 40)); // P08's resume
    final again = engine.uploads.last;
    expect(again.taskId, isNot(old.taskId));
    // The plugin's late canceled for the old enqueue is not the new one's.
    engine.emit(EngineStatus(old.taskId, old.metaData, state: EngineState.canceled));
    await settle();
    expect(probe.probed, isEmpty);
    engine.emit(
      EngineStatus(
        again.taskId,
        again.metaData,
        state: EngineState.complete,
        headers: const {'sfm-file-id': 'node-1'},
      ),
    );
    expect((updates.last.phase, updates.last.fileId), (TransferPhase.completed, 'node-1'));
  });

  test('a failed attempt of a job enqueued again goes on from the server', () async {
    await transfers.enqueueUpload(job());
    await transfers.cancel('u1');
    await transfers.enqueueUpload(job(offset: 40));
    probe.offsets.add(const TusOffsetKnown(60));
    failLast();
    await settle();
    expect(probe.probed, [url]);
    expect(engine.uploads.last.headers['Upload-Offset'], '60');
  });

  test('an upload goes in chunks, each from the offset the server confirmed', () async {
    final own = FakeTransferEngine();
    final ownProbe = FakeOffsetProbe();
    final chunked = ResumableTransfers(
      engine: own,
      probe: ownProbe,
      backoff: (_) => Duration.zero,
      chunkBytes: 40,
    );
    final seen = <TransferProgress>[];
    chunked.updates.listen(seen.add);
    await chunked.enqueueUpload(job());
    void took(int confirmed) {
      final last = own.uploads.last;
      own.emit(
        EngineStatus(
          last.taskId,
          last.metaData,
          state: EngineState.complete,
          httpStatus: 204,
          headers: {'upload-offset': '$confirmed'},
        ),
      );
    }

    final first = own.uploads.single;
    expect((first.headers['Range'], first.last), ('bytes=0-39', false));
    own.emit(EngineProgress(first.taskId, first.metaData, fraction: 0.5, expectedBytes: 40));
    expect(seen.last.bytesDone, 20);
    took(40);
    await settle();
    expect((own.uploads.last.headers['Range'], own.uploads.last.last), ('bytes=40-79', false));
    took(80);
    await settle();
    final last = own.uploads.last;
    expect((last.headers['Range'], last.last), ('bytes=80-99', true));
    expect(ownProbe.probed, isEmpty, reason: 'the confirmed offsets spare a HEAD per chunk');
    own.emit(
      EngineStatus(
        last.taskId,
        last.metaData,
        state: EngineState.complete,
        headers: const {'sfm-file-id': 'node-3', 'upload-offset': '100'},
      ),
    );
    expect((seen.last.phase, seen.last.fileId), (TransferPhase.completed, 'node-3'));
  });

  test('a chunk answered without Upload-Offset asks the server where it stands', () async {
    final own = FakeTransferEngine();
    final ownProbe = FakeOffsetProbe()..offsets.add(const TusOffsetKnown(40));
    final chunked = ResumableTransfers(
      engine: own,
      probe: ownProbe,
      backoff: (_) => Duration.zero,
      chunkBytes: 40,
    );
    await chunked.enqueueUpload(job());
    final first = own.uploads.single;
    own.emit(EngineStatus(first.taskId, first.metaData, state: EngineState.complete));
    await settle();
    expect(ownProbe.probed, [url]);
    expect(own.uploads.last.headers['Range'], 'bytes=40-79');
  });

  test('a canceled nobody asked for (iOS after a force quit) is a failure to retry', () async {
    await transfers.enqueueUpload(job());
    probe.offsets.add(const TusOffsetKnown(40));
    failLast(state: EngineState.canceled);
    await settle();
    expect(engine.uploads.last.headers['Upload-Offset'], '40');
    expect(updates.map((u) => u.phase), isNot(contains(TransferPhase.canceled)));
  });

  test('cancel stops every task the engine holds for the job, and only those', () async {
    engine.held
      ..['u9.5.2'] =
          '{"v":1,"kind":"upload","id":"u9","gen":5,"path":"/a","url":"https://x/u","size":9,'
          '"offset":3,"end":9,"stalls":0,"attempt":2,"name":"a"}'
      ..['d5.7'] = '{"v":1,"kind":"download","id":"d5","gen":7}'
      ..['other.1'] = '{"v":1,"kind":"download","id":"other","gen":1}';
    await transfers.cancel('u9');
    await transfers.cancel('d5');
    expect(engine.cancelled, ['u9.5.2', 'd5.7']);
    expect(engine.held.keys, ['other.1']);
  });

  test('an engine that throws on enqueue refused the task', () async {
    engine.enqueueError = PlatformException(code: 'enqueue');
    await transfers.enqueueDownload(
      DownloadJob(id: 'd1', url: content, destinationPath: '/data/a.bin', displayName: 'a.bin'),
    );
    expect((updates.last.phase, updates.last.errorCode), (TransferPhase.failed, 'download_failed'));
    // Each refused attempt is one more without progress, up to the limit.
    probe.offsets.addAll(List.filled(5, const TusOffsetKnown(0)));
    await transfers.enqueueUpload(job());
    await settle();
    expect(probe.probed, hasLength(5));
    expect(updates.last.errorCode, 'upload_stalled');
  });

  test('an error nothing expects ends the upload failed instead of leaving it running', () async {
    final errors = <Object>[];
    final seen = <TransferProgress>[];
    await runZonedGuarded(() async {
      // Made in this zone: the engine's events reach it here.
      final own = FakeTransferEngine();
      final mine = ResumableTransfers(
        engine: own,
        probe: FakeOffsetProbe(), // no answer queued: a RangeError, nothing it expects
        backoff: (_) => Duration.zero,
      );
      mine.updates.listen(seen.add);
      await mine.enqueueUpload(job());
      final first = own.uploads.single;
      own.emit(EngineStatus(first.taskId, first.metaData, state: EngineState.failed));
      await settle();
    }, (error, _) => errors.add(error));
    expect(errors.single, isA<RangeError>());
    expect((seen.last.phase, seen.last.errorCode), (TransferPhase.failed, 'unexpected'));
  });

  test('an upload whose probe hits a TLS failure goes on as unanswered, to an end', () async {
    // A plain TCP server on an https URL: the handshake fails, as behind a captive portal.
    final server = await ServerSocket.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(server.close);
    server.listen((socket) {
      socket.write('HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n');
      unawaited(socket.flush().then((_) => socket.close()));
    });
    final tls = Uri.parse('https://127.0.0.1:${server.port}/v1/uploads/abc');
    final own = FakeTransferEngine();
    final real = ResumableTransfers(
      engine: own,
      probe: OffsetProbe(),
      backoff: (_) => Duration.zero,
    );
    final seen = <TransferProgress>[];
    real.updates.listen(seen.add);
    await real.enqueueUpload(
      UploadJob(
        id: 'u1',
        localPath: '/data/a.bin',
        uploadUrl: tls,
        size: 100,
        offset: 0,
        displayName: 'a.bin',
      ),
    );
    final first = own.uploads.single;
    own.emit(EngineStatus(first.taskId, first.metaData, state: EngineState.failed));
    for (var i = 0; i < 100 && seen.last.phase != TransferPhase.failed; i++) {
      await Future<void>.delayed(const Duration(milliseconds: 50));
    }
    expect((seen.last.phase, seen.last.errorCode), (TransferPhase.failed, 'upload_stalled'));
  });

  group('the journal', () {
    late MemoryTransferJournal journal;
    late FakeTransferEngine own;

    setUp(() {
      journal = MemoryTransferJournal();
      own = FakeTransferEngine();
    });

    ResumableTransfers process(FakeTransferEngine engine, OffsetProbe probe) => ResumableTransfers(
      engine: engine,
      probe: probe,
      journal: journal,
      backoff: (_) => Duration.zero,
    );

    void failOwn() {
      final last = own.uploads.last;
      own.emit(EngineStatus(last.taskId, last.metaData, state: EngineState.failed));
    }

    test('holds an upload only while no engine task carries it', () async {
      final hanging = Completer<TusOffset>();
      final transfers = process(own, _AnswerProbe(() => hanging.future));
      await transfers.enqueueUpload(job());
      expect(journal.entries, isEmpty, reason: 'the engine took the first attempt');
      failOwn();
      await settle();
      expect(journal.entries.keys, ['u1'], reason: 'asking the server: no task carries it');
      hanging.complete(const TusOffsetKnown(40));
      await settle();
      expect(journal.entries, isEmpty, reason: 'the engine took the next attempt');
    });

    test('lets the next process take up an upload left between two attempts', () async {
      await process(own, _AnswerProbe(() => Completer<TusOffset>().future)).enqueueUpload(job());
      failOwn();
      await settle(); // the process dies while it asks the server
      final engine2 = FakeTransferEngine();
      final probe2 = FakeOffsetProbe()..offsets.add(const TusOffsetKnown(40));
      final next = process(engine2, probe2);
      final seen = <TransferProgress>[];
      next.updates.listen(seen.add);
      await next.start();
      await settle();
      expect(engine2.uploads.single.headers['Upload-Offset'], '40');
      expect(
        (seen.last.id, seen.last.phase, seen.last.bytesDone),
        ('u1', TransferPhase.running, 40),
      );
    });

    test('leaves an upload the engine still holds to it after a restart', () async {
      await process(own, _AnswerProbe(() => Completer<TusOffset>().future)).enqueueUpload(job());
      failOwn();
      await settle();
      final engine2 = FakeTransferEngine()..held['u1.x'] = journal.entries['u1']!;
      final probe2 = FakeOffsetProbe();
      await process(engine2, probe2).start();
      await settle();
      expect(probe2.probed, isEmpty);
      expect(engine2.uploads, isEmpty);
      expect(journal.entries, isEmpty);
    });

    test('forgets a job canceled before the next process starts', () async {
      final transfers = process(own, _AnswerProbe(() => Completer<TusOffset>().future));
      await transfers.enqueueUpload(job());
      failOwn();
      await settle();
      await transfers.cancel('u1');
      expect(journal.entries, isEmpty);
    });
  });
}

/// Answers each offset question with what [answer] returns.
class _AnswerProbe implements OffsetProbe {
  _AnswerProbe(this.answer);

  final Future<TusOffset> Function() answer;

  @override
  Future<TusOffset> offset(Uri uploadUrl) => answer();

  @override
  Future<String?> finish(Uri uploadUrl, int size) => Completer<String?>().future;
}
