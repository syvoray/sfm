// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:convert';
import 'dart:math' as math;

import '../models.dart';
import 'offset_probe.dart';
import 'transfer_engine.dart';
import 'transfer_journal.dart';

/// The wait before the next attempt: none after progress, then 2, 4, 8 and 16 seconds.
Duration defaultBackoff(int stalls) =>
    stalls == 0 ? Duration.zero : Duration(seconds: 1 << stalls.clamp(1, 4));

/// The most bytes one upload attempt sends. On iOS the plugin copies a ranged body into a file of
/// its own before sending it, and proxies refuse bigger requests (Cloudflare stops at 100 MB).
const defaultChunkBytes = 64 << 20;

/// What every metaData of ours says: its kind, its job and the enqueue it belongs to.
typedef _Meta = ({String kind, String id, int gen, Map<String, Object?> json});

/// Null for metaData this module did not write.
_Meta? _metaOf(String metaData) {
  final Object? decoded;
  try {
    decoded = jsonDecode(metaData);
  } on FormatException {
    return null;
  }
  if (decoded case {'v': 1, 'kind': final String kind, 'id': final String id, 'gen': final int gen}
      when decoded is Map<String, Object?>) {
    return (kind: kind, id: id, gen: gen, json: decoded);
  }
  return null;
}

/// One upload attempt, as its metaData carries it: everything needed to go on survives a restart.
class _Attempt {
  const _Attempt({
    required this.id,
    required this.gen,
    required this.path,
    required this.url,
    required this.size,
    required this.offset,
    required this.end,
    required this.stalls,
    required this.attempt,
    required this.name,
  });

  /// Null for metaData this module did not write.
  static _Attempt? fromJson(Map<String, Object?> json) => switch (json) {
    {
      'id': final String id,
      'gen': final int gen,
      'path': final String path,
      'url': final String url,
      'size': final int size,
      'offset': final int offset,
      'end': final int end,
      'stalls': final int stalls,
      'attempt': final int attempt,
      'name': final String name,
    } =>
      _Attempt(
        id: id,
        gen: gen,
        path: path,
        url: Uri.parse(url),
        size: size,
        offset: offset,
        end: end,
        stalls: stalls,
        attempt: attempt,
        name: name,
      ),
    _ => null,
  };

  final String id;

  /// The enqueue this attempt belongs to: a job enqueued again (paused, then resumed) starts a new
  /// generation, and the late events of the old one are not taken for the new one's.
  final int gen;
  final String path;
  final Uri url;
  final int size;
  final int offset; // where this attempt starts
  final int end; // where it stops (exclusive): size when it sends the last bytes
  final int stalls; // attempts in a row without progress
  final int attempt;
  final String name;

  String get taskId => '$id.$gen.$attempt';

  _Attempt next({required int offset, required int stalls}) =>
      copy(offset: offset, stalls: stalls, attempt: attempt + 1);

  _Attempt copy({int? offset, int? end, int? stalls, int? attempt}) => _Attempt(
    id: id,
    gen: gen,
    path: path,
    url: url,
    size: size,
    offset: offset ?? this.offset,
    end: end ?? this.end,
    stalls: stalls ?? this.stalls,
    attempt: attempt ?? this.attempt,
    name: name,
  );

  String toJson() => jsonEncode({
    'v': 1,
    'kind': 'upload',
    'id': id,
    'gen': gen,
    'path': path,
    'url': url.toString(),
    'size': size,
    'offset': offset,
    'end': end,
    'stalls': stalls,
    'attempt': attempt,
    'name': name,
  });
}

/// Uploads and downloads over a [TransferEngine]. An upload is a tus resource the app already
/// made: each attempt is one PATCH of at most chunkBytes from the offset the server has, and the
/// next one starts from the offset the server confirms (the plugin cannot do that by itself: the
/// server answers 409 to an old offset). Between two attempts the upload lives in the journal, so
/// that the next process takes it up if this one dies there.
class ResumableTransfers {
  ResumableTransfers({
    required this._engine,
    required this._probe,
    TransferJournal? journal,
    this._backoff = defaultBackoff,
    this._maxStalls = 5,
    this._chunkBytes = defaultChunkBytes,
  }) : _journal = journal ?? MemoryTransferJournal() {
    // A Dart stream: no platform channel is touched here.
    _engine.events.listen(_onEvent);
  }

  final TransferEngine _engine;
  final OffsetProbe _probe;
  final TransferJournal _journal;
  final Duration Function(int stalls) _backoff;
  final int _maxStalls;
  final int _chunkBytes;

  final _updates = StreamController<TransferProgress>.broadcast(sync: true);

  /// The enqueue each job is at in this process. A job heard of only after a restart takes the
  /// generation of its first event.
  final _current = <String, int>{};

  /// Jobs canceled in this process and not enqueued since: their events are ignored.
  final _canceled = <String>{};

  /// Jobs whose chain (probe, wait, next attempt) runs now: one at a time per job.
  final _chains = <String>{};

  /// The last total a download's progress reported.
  final _totals = <String, int>{};

  var _lastGen = 0;
  Future<void>? _started;

  TransferEngine get engine => _engine;

  /// Broadcast.
  Stream<TransferProgress> get updates => _updates.stream;

  /// Starts the engine once, then takes up the uploads a process before this one left between two
  /// attempts. Enqueue calls it too.
  Future<void> start() => _started ??= _startNow();

  Future<void> _startNow() async {
    await _engine.start();
    final pending = await _journal.read();
    if (pending.isEmpty) {
      return;
    }
    final held = {
      for (final task in await _engine.liveTasks())
        if (_metaOf(task.metaData) case final meta?) meta.id,
    };
    for (final MapEntry(key: id, value: entry) in pending.entries) {
      final attempt = switch (_metaOf(entry)) {
        final meta? when meta.kind == 'upload' => _Attempt.fromJson(meta.json),
        _ => null,
      };
      if (attempt == null || held.contains(id)) {
        await _journal.remove(id); // the engine carries it on, or it is not ours to read
        continue;
      }
      if (_canceled.contains(id) || (_current[id] ?? attempt.gen) != attempt.gen) {
        continue; // canceled or enqueued again in this process meanwhile
      }
      _current[id] = attempt.gen;
      _chain(attempt, () => _afterFailure(attempt));
    }
  }

  Future<void> enqueueUpload(UploadJob job) async {
    await start();
    final gen = _enqueued(job.id);
    _emit(
      TransferProgress(
        id: job.id,
        phase: TransferPhase.queued,
        bytesDone: job.offset,
        bytesTotal: job.size,
      ),
    );
    final first = _Attempt(
      id: job.id,
      gen: gen,
      path: job.localPath,
      url: job.uploadUrl,
      size: job.size,
      offset: job.offset,
      end: job.size,
      stalls: 0,
      attempt: 1,
      name: job.displayName,
    );
    await _guarded(first, () => job.offset >= job.size ? _finish(first) : _send(first));
  }

  Future<void> enqueueDownload(DownloadJob job) async {
    await start();
    final gen = _enqueued(job.id);
    _totals.remove(job.id);
    _emit(TransferProgress(id: job.id, phase: TransferPhase.queued, bytesDone: 0, bytesTotal: -1));
    bool taken;
    try {
      taken = await _engine.enqueueDownload(
        EngineDownload(
          taskId: '${job.id}.$gen',
          url: job.url,
          destinationPath: job.destinationPath,
          displayName: job.displayName,
          metaData: jsonEncode({'v': 1, 'kind': 'download', 'id': job.id, 'gen': gen}),
        ),
      );
    } on Exception {
      taken = false; // the engine threw (a platform error): as a refusal
    }
    if (!taken && _current[job.id] == gen && !_canceled.contains(job.id)) {
      _downloadFailed(job.id, 'download_failed');
    }
  }

  /// Stops every task and every wait of the job, a task of a process before this one too. Says
  /// nothing: the caller owns the job's state (paused, canceled), and the engine's canceled event
  /// that follows is not one to report.
  Future<void> cancel(String id) async {
    _canceled.add(id);
    _current.remove(id);
    await _journal.remove(id);
    for (final task in await _engine.liveTasks()) {
      if (_metaOf(task.metaData)?.id == id) {
        await _engine.cancel(task.taskId);
      }
    }
  }

  /// A new generation for the job, which the events of older ones no longer reach.
  int _enqueued(String id) {
    final gen = _lastGen = math.max(DateTime.now().microsecondsSinceEpoch, _lastGen + 1);
    _canceled.remove(id);
    _current[id] = gen;
    return gen;
  }

  bool _isCurrent(_Attempt attempt) =>
      !_canceled.contains(attempt.id) && _current[attempt.id] == attempt.gen;

  void _emit(TransferProgress progress) => _updates.add(progress);

  /// The job's end: completed or failed. Nothing of it waits in the journal any more.
  void _end(TransferProgress progress) {
    unawaited(_journal.remove(progress.id));
    _emit(progress);
  }

  /// Every event is read from its metaData, never from what this object remembers (but the
  /// canceled jobs and the generations), so that one delivered after a restart is handled alike.
  void _onEvent(EngineEvent event) {
    final meta = _metaOf(event.metaData);
    if (meta == null || _canceled.contains(meta.id)) {
      return;
    }
    if (_current[meta.id] case final current? when current != meta.gen) {
      return; // a task of an enqueue the job has left behind
    }
    _current[meta.id] = meta.gen;
    switch (meta.kind) {
      case 'upload':
        if (_Attempt.fromJson(meta.json) case final attempt?) {
          _onUpload(attempt, event);
        }
      case 'download':
        _onDownload(meta.id, event);
    }
  }

  void _onUpload(_Attempt attempt, EngineEvent event) {
    switch (event) {
      case EngineProgress(:final fraction, :final expectedBytes):
        // What this attempt sent: Android measures the range, desktop the whole file from 0.
        final sent = expectedBytes >= 0
            ? fraction * expectedBytes
            : fraction * (attempt.end - attempt.offset);
        _emit(
          TransferProgress(
            id: attempt.id,
            phase: TransferPhase.running,
            bytesDone: (attempt.offset + sent).round().clamp(attempt.offset, attempt.end),
            bytesTotal: attempt.size,
          ),
        );
      case EngineStatus(state: EngineState.complete, :final headers)
          when (headers['sfm-file-id'] ?? '').isNotEmpty:
        _completed(attempt, headers['sfm-file-id']!);
      case EngineStatus(state: EngineState.complete, :final headers):
        // A chunk the server took: the next one goes on from the offset it confirms.
        final confirmed = int.tryParse(headers['upload-offset'] ?? '');
        _chain(attempt, () => _afterChunk(attempt, confirmed));
      case EngineStatus(state: EngineState.failed || EngineState.notFound || EngineState.canceled):
        // A canceled the app asked for is never heard here (cancel stops listening to the job):
        // this one is the system's, as when iOS cancels the tasks of an app the user force quit.
        _chain(attempt, () => _afterFailure(attempt));
      case EngineStatus():
        break; // running comes from the progress; the rest says nothing new
    }
  }

  void _onDownload(String id, EngineEvent event) {
    switch (event) {
      case EngineProgress(:final fraction, :final expectedBytes):
        if (expectedBytes >= 0) {
          _totals[id] = expectedBytes;
        }
        _emit(
          TransferProgress(
            id: id,
            phase: TransferPhase.running,
            bytesDone: expectedBytes >= 0 ? (fraction * expectedBytes).round() : 0,
            bytesTotal: expectedBytes >= 0 ? expectedBytes : -1,
          ),
        );
      case EngineStatus(state: EngineState.complete):
        final total = _totals[id] ?? -1;
        _emit(
          TransferProgress(
            id: id,
            phase: TransferPhase.completed,
            bytesDone: total,
            bytesTotal: total,
          ),
        );
      case EngineStatus(state: EngineState.failed, :final httpStatus):
        _downloadFailed(
          id,
          httpStatus == 401 || httpStatus == 403 ? 'download_unauthorized' : 'download_failed',
        );
      case EngineStatus(state: EngineState.notFound):
        _downloadFailed(id, 'not_found');
      case EngineStatus(state: EngineState.canceled):
        // Not one the app asked for (see _onUpload): the system's.
        _downloadFailed(id, 'download_failed');
      case EngineStatus():
        break;
    }
  }

  void _downloadFailed(String id, String code) => _emit(
    TransferProgress(
      id: id,
      phase: TransferPhase.failed,
      bytesDone: 0,
      bytesTotal: _totals[id] ?? -1,
      errorCode: code,
    ),
  );

  /// Runs the chain that follows an engine event, one per job at a time.
  void _chain(_Attempt attempt, Future<void> Function() body) {
    if (!_chains.add(attempt.id)) {
      return;
    }
    unawaited(_guarded(attempt, body).whenComplete(() => _chains.remove(attempt.id)));
  }

  /// Runs [body]; an error nothing else catches ends the job as failed, so that it never stays
  /// running, and goes on, for the logs.
  Future<void> _guarded(_Attempt attempt, Future<void> Function() body) async {
    try {
      await body();
    } on Object catch (error, stack) {
      if (_isCurrent(attempt)) {
        _end(
          TransferProgress(
            id: attempt.id,
            phase: TransferPhase.failed,
            bytesDone: attempt.offset,
            bytesTotal: attempt.size,
            errorCode: 'unexpected',
          ),
        );
      }
      Error.throwWithStackTrace(error, stack);
    }
  }

  Future<void> _send(_Attempt attempt) async {
    if (!_isCurrent(attempt)) {
      return;
    }
    final sending = attempt.copy(end: math.min(attempt.offset + _chunkBytes, attempt.size));
    if (sending.attempt > 1) {
      // Goes on from what the server has: said again, also to a process that only now hears of
      // the job (a failure delivered after a restart).
      _emit(
        TransferProgress(
          id: sending.id,
          phase: TransferPhase.running,
          bytesDone: sending.offset,
          bytesTotal: sending.size,
        ),
      );
    }
    // No engine task carries the upload until the engine takes this one.
    await _journal.write(sending.id, sending.toJson());
    bool taken;
    try {
      taken = await _engine.enqueueUpload(
        EngineUpload(
          taskId: sending.taskId,
          filePath: sending.path,
          url: sending.url,
          headers: {
            'Tus-Resumable': '1.0.0',
            'Upload-Offset': '${sending.offset}',
            // A whole file goes without one: on iOS a ranged body is copied before it is sent.
            if (sending.offset > 0 || sending.end < sending.size)
              'Range': 'bytes=${sending.offset}-${sending.end - 1}',
          },
          contentType: 'application/offset+octet-stream',
          displayName: sending.name,
          metaData: sending.toJson(),
          last: sending.end == sending.size,
        ),
      );
    } on Exception {
      taken = false; // the engine threw (a platform error): as a refusal
    }
    if (!_isCurrent(sending)) {
      if (taken) {
        await _engine.cancel(sending.taskId); // canceled while the engine was taking it
      }
      return;
    }
    if (taken) {
      await _journal.remove(sending.id);
    } else {
      // An attempt the engine refused is one more without progress.
      await _afterFailure(sending);
    }
  }

  /// After a chunk the server took: the next chunk from the offset it confirmed, or, without one,
  /// from what it says now.
  Future<void> _afterChunk(_Attempt attempt, int? confirmed) async {
    switch (confirmed) {
      case final offset? when offset >= attempt.size:
        await _finish(attempt);
      case final offset? when offset > attempt.offset:
        await _send(attempt.next(offset: offset, stalls: 0));
      default:
        await _afterFailure(attempt);
    }
  }

  /// After an attempt that did not end the upload: the server says where it stands.
  Future<void> _afterFailure(_Attempt attempt) async {
    if (!_isCurrent(attempt)) {
      return;
    }
    await _journal.write(attempt.id, attempt.toJson());
    final TusOffset found;
    try {
      found = await _probe.offset(attempt.url);
    } on TusProbeException {
      // No answer: one more attempt without progress, then ask again.
      if (await _waitAfterStall(attempt, attempt.offset) case final waited?) {
        await _afterFailure(waited);
      }
      return;
    }
    if (!_isCurrent(attempt)) {
      return;
    }
    switch (found) {
      case TusOffsetKnown(:final offset) when offset >= attempt.size:
        await _finish(attempt);
      case TusOffsetKnown(:final offset) when offset > attempt.offset:
        await Future<void>.delayed(_backoff(0));
        await _send(attempt.next(offset: offset, stalls: 0));
      case TusOffsetKnown(:final offset):
        if (await _waitAfterStall(attempt, offset) case final waited?) {
          await _send(waited.next(offset: offset, stalls: waited.stalls));
        }
      case TusUploadGone():
        await _finish(attempt);
    }
  }

  /// Counts one more attempt without progress: null, once the job failed with upload_stalled
  /// (at [offset]) or was canceled or enqueued again meanwhile; otherwise [attempt] with the
  /// count, after the wait.
  Future<_Attempt?> _waitAfterStall(_Attempt attempt, int offset) async {
    final stalls = attempt.stalls + 1;
    if (stalls >= _maxStalls) {
      _end(
        TransferProgress(
          id: attempt.id,
          phase: TransferPhase.failed,
          bytesDone: offset,
          bytesTotal: attempt.size,
          errorCode: 'upload_stalled',
        ),
      );
      return null;
    }
    final waiting = attempt.copy(stalls: stalls);
    await _journal.write(waiting.id, waiting.toJson());
    await Future<void>.delayed(_backoff(stalls));
    return _isCurrent(waiting) ? waiting : null;
  }

  /// The server has every byte, or no longer knows the upload: an empty PATCH at the size
  /// collects its result.
  Future<void> _finish(_Attempt attempt) async {
    if (!_isCurrent(attempt)) {
      return;
    }
    await _journal.write(attempt.id, attempt.toJson());
    final String? fileId;
    try {
      fileId = await _probe.finish(attempt.url, attempt.size);
    } on TusProbeException {
      if (await _waitAfterStall(attempt, attempt.offset) case final waited?) {
        await _afterFailure(waited);
      }
      return;
    }
    if (!_isCurrent(attempt)) {
      return;
    }
    if (fileId != null) {
      _completed(attempt, fileId);
    } else {
      _end(
        TransferProgress(
          id: attempt.id,
          phase: TransferPhase.failed,
          bytesDone: attempt.offset,
          bytesTotal: attempt.size,
          errorCode: 'upload_gone',
        ),
      );
    }
  }

  void _completed(_Attempt attempt, String fileId) => _end(
    TransferProgress(
      id: attempt.id,
      phase: TransferPhase.completed,
      bytesDone: attempt.size,
      bytesTotal: attempt.size,
      fileId: fileId,
    ),
  );
}
