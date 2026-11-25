// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:convert';
import 'dart:io';

import 'package:dio/dio.dart';
import 'package:path/path.dart' as p;
import 'package:sfm_api/sfm_api.dart';

import '../../platform.dart';
import '../cache/download_files.dart';
import '../cache/local_cache.dart';
import '../ids.dart';
import '../mapping.dart';
import '../models.dart';
import 'folder_plan.dart';
import 'transfer.dart';

/// One transfer running in the app: its cancel token and the wait between tries.
class _Run {
  _Run(this.kind);
  final TransferKind kind;
  final CancelToken cancel = CancelToken();
  Completer<void>? wait;

  void stop() {
    cancel.cancel();
    final w = wait;
    if (w != null && !w.isCompleted) {
      w.complete();
    }
  }
}

/// Uploads and downloads of one server: queued, run a few at a time, retried, paused, resumed and
/// saved in the local cache so that they survive a restart. With background transfers
/// (capabilities.backgroundTransfers) the platform carries the bytes; the app creates the upload
/// (with the token) and hands over only the upload URL.
class TransferManager {
  TransferManager({
    required this._api,
    required this._cache,
    required this._serverId,
    required this._platform,
    DateTime Function()? now,
    this.parallelUploads = 2,
    this.parallelDownloads = 2,
    this.chunkSize = TusUploader.defaultChunkSize,
    this.retryDelays = const [
      Duration(seconds: 2),
      Duration(seconds: 4),
      Duration(seconds: 8),
      Duration(seconds: 16),
      Duration(seconds: 32),
    ],
  }) : _now = now ?? DateTime.now;

  /// Progress is saved at most this often; every change of status at once.
  static const _progressSaves = Duration(seconds: 2);

  final SfmApi _api;
  final LocalCache _cache;
  final String _serverId;
  final PlatformServices _platform;
  final DateTime Function() _now;
  final int parallelUploads;
  final int parallelDownloads;
  final int chunkSize;
  final List<Duration> retryDelays;

  final Map<String, Transfer> _byId = {}; // in creation order
  final Map<String, _Run> _runs = {};
  final Map<String, SfmFile> _sources = {}; // the files of downloads queued in this run
  final Map<String, DateTime> _savedAt = {};
  final StreamController<List<Transfer>> _changes = StreamController.broadcast();
  StreamSubscription<TransferUpdate>? _updates;
  Future<void> _saving = Future.value();
  bool _disposed = false;

  bool get _background => _platform.capabilities.backgroundTransfers;

  /// The current list on every change; a new listener gets the latest list first.
  Stream<List<Transfer>> get transfers => Stream.multi((listener) {
    listener.add(current);
    final sub = _changes.stream.listen(listener.add, onDone: listener.close);
    listener.onCancel = sub.cancel;
  });

  List<Transfer> get current => List.unmodifiable(_byId.values);

  /// Loads saved transfers; continues unfinished uploads from the offset the server reports
  /// (paused ones stay paused); listens to platform background updates.
  Future<void> start() async {
    for (final json in await _cache.transfers(_serverId)) {
      final t = Transfer.fromJson(jsonDecode(json) as Map<String, Object?>);
      final unfinished = t.status == TransferStatus.queued || t.status == TransferStatus.running;
      // Without background transfers nothing runs while the app is closed: queue them again.
      _byId[t.id] = unfinished && !_background ? t.copyWith(status: TransferStatus.queued) : t;
    }
    _updates = _platform.backgroundTransfers.updates.listen(_onUpdate);
    _emit();
    _pump();
  }

  Future<List<String>> uploadFiles(
    List<PickedFile> files, {
    required String parentId,
    String onConflict = 'version',
  }) async {
    final ids = <String>[];
    for (final f in files) {
      ids.add(
        _add(
          Transfer(
            id: newUuid(),
            kind: TransferKind.upload,
            status: TransferStatus.queued,
            name: f.name,
            localPath: f.path,
            bytesDone: 0,
            bytesTotal: f.size,
            createdAt: _now(),
            parentId: parentId,
            clientMTime: f.modified,
            onConflict: onConflict,
            temporarySource: f.temporary,
          ),
        ),
      );
    }
    _pump();
    return ids;
  }

  /// Recreates the folder tree under parentId (reusing folders that exist) and queues every file
  /// with its modification time as client_mtime and on_conflict version. Returns the transfer
  /// ids. A folder whose name a file holds fails, and so do the files inside it (name_conflict).
  Future<List<String>> uploadFolder(PickedFolder folder, {required String parentId}) async {
    final plan = planFolderUpload(folder);
    final folderIds = <String, String?>{};
    for (final path in plan.folders) {
      final parent = path.isEmpty ? parentId : folderIds[_dirname(path)];
      folderIds[path] = parent == null
          ? null
          : await _folder(parent, path.isEmpty ? folder.name : _basename(path));
    }
    final ids = <String>[];
    for (final entry in plan.files) {
      final dir = folderIds[_dirname(entry.relativePath)];
      ids.add(
        _add(
          Transfer(
            id: newUuid(),
            kind: TransferKind.upload,
            status: dir == null ? TransferStatus.failed : TransferStatus.queued,
            name: _basename(entry.relativePath),
            localPath: p.joinAll([folder.path, ...entry.relativePath.split('/')]),
            bytesDone: 0,
            bytesTotal: entry.size,
            createdAt: _now(),
            parentId: dir,
            clientMTime: entry.modified,
            errorCode: dir == null ? 'name_conflict' : null,
          ),
        ),
      );
    }
    _pump();
    return ids;
  }

  /// Downloads into the cache (destinationPath null) or to destinationPath (save as).
  Future<String> download(SfmFile file, {String? destinationPath}) async {
    final path =
        destinationPath ??
        await _cache.downloadTarget(_serverId, file.id, file.versionId, file.name);
    final id = newUuid();
    _sources[id] = file;
    _add(
      Transfer(
        id: id,
        kind: TransferKind.download,
        status: TransferStatus.queued,
        name: file.name,
        localPath: path,
        bytesDone: 0,
        bytesTotal: file.size,
        createdAt: _now(),
        fileId: file.id,
        versionId: file.versionId,
        toCache: destinationPath == null,
      ),
    );
    _pump();
    return id;
  }

  Future<void> pause(String id) async {
    final t = _byId[id];
    if (t == null || (t.status != TransferStatus.queued && t.status != TransferStatus.running)) {
      return;
    }
    final run = _runs.remove(id);
    run?.stop();
    if (run == null && t.status == TransferStatus.running) {
      await _platform.backgroundTransfers.cancel(id); // handed over to the platform
    }
    _set(id, (t) => t.copyWith(status: TransferStatus.paused), save: true);
    _pump();
  }

  Future<void> resume(String id) async {
    if (_byId[id]?.status != TransferStatus.paused) {
      return;
    }
    _set(id, (t) => t.copyWith(status: TransferStatus.queued, attempts: 0), save: true);
    _pump();
  }

  /// An unfinished upload is also abandoned on the server.
  Future<void> cancel(String id) async {
    final t = _byId[id];
    if (t == null || t.finished) {
      return;
    }
    final handedOver = _runs[id] == null && t.status == TransferStatus.running;
    _stop(id);
    if (handedOver) {
      await _platform.backgroundTransfers.cancel(id);
    }
    _set(id, (t) => t.copyWith(status: TransferStatus.canceled), save: true);
    await _letGoOfSource(t);
    final url = t.uploadUrl;
    if (t.kind == TransferKind.upload && url != null && t.fileId == null) {
      try {
        await _api.uploads.abandon(url);
      } on SfmApiException {
        // Unreachable: the server drops it when it expires.
      }
    }
    _pump();
  }

  Future<void> retry(String id) async {
    if (_byId[id]?.status != TransferStatus.failed) {
      return;
    }
    _set(
      id,
      (t) => t.copyWith(status: TransferStatus.queued, attempts: 0, errorCode: null),
      save: true,
    );
    _pump();
  }

  /// Drops completed and canceled ones.
  Future<void> clearFinished() async {
    for (final t in _byId.values.where((t) => t.finished).toList()) {
      _byId.remove(t.id);
      await _cache.deleteTransfer(t.id);
    }
    _emit();
  }

  /// Stops and forgets every transfer, for another account signing in on this device: nothing
  /// runs or is saved any more, and the platform drops what it carries. Deleting the saved copies
  /// is the caller's (LocalCache.clearServerData), once this returns.
  Future<void> forgetAll() async {
    for (final t in _byId.values.toList()) {
      final handedOver = _runs[t.id] == null && t.status == TransferStatus.running;
      _stop(t.id);
      if (handedOver) {
        await _platform.backgroundTransfers.cancel(t.id);
      }
    }
    _byId.clear();
    _sources.clear();
    _emit();
    await _saving; // a save already on its way lands before the caller deletes
  }

  /// Stops what runs in the app; the saved transfers continue at the next start.
  Future<void> dispose() async {
    _disposed = true;
    for (final run in _runs.values) {
      run.stop();
    }
    _runs.clear();
    await _updates?.cancel();
    await _saving;
    await _changes.close();
  }

  /// A folder called name in parentId: created, or the one already there (in any case); null when
  /// a file holds the name.
  Future<String?> _folder(String parentId, String name) async {
    try {
      return (await _api.nodes.createFolder(parentId, name)).id;
    } on SfmApiException catch (e) {
      if (e.code != 'name_conflict') {
        rethrow;
      }
    }
    String? cursor;
    do {
      final page = nodePageFromApi(await _api.nodes.children(parentId, cursor: cursor));
      for (final node in page.items) {
        if (node.name.toLowerCase() == name.toLowerCase()) {
          return node.isFolder ? node.id : null;
        }
      }
      cursor = page.nextCursor;
    } while (cursor != null);
    return null;
  }

  String _add(Transfer t) {
    _byId[t.id] = t;
    _save(t);
    _emit();
    return t.id;
  }

  /// Starts queued transfers, in the order they were made, while there are free places.
  void _pump() {
    if (_disposed) {
      return;
    }
    for (final kind in TransferKind.values) {
      final places = kind == TransferKind.upload ? parallelUploads : parallelDownloads;
      var running = _runs.values.where((r) => r.kind == kind).length;
      for (final t in _byId.values.toList()) {
        if (running >= places) {
          break;
        }
        if (t.kind == kind && t.status == TransferStatus.queued && !_runs.containsKey(t.id)) {
          running++;
          final run = _runs[t.id] = _Run(kind);
          unawaited(
            _drive(t.id, run).whenComplete(() {
              if (identical(_runs[t.id], run)) {
                _runs.remove(t.id);
              }
              _pump();
            }),
          );
        }
      }
    }
  }

  /// Runs one transfer to its end, retrying transient failures.
  Future<void> _drive(String id, _Run run) async {
    _set(id, (t) => t.copyWith(status: TransferStatus.running, errorCode: null), save: true);
    while (true) {
      final before = _byId[id]!.bytesDone;
      try {
        if (_byId[id]!.kind == TransferKind.upload) {
          await _upload(id, run);
        } else {
          await _download(id, run);
        }
        return;
      } on SfmApiException catch (e) {
        if (!_current(id, run)) {
          return; // paused, canceled or disposed: that state stands
        }
        final t = _byId[id]!;
        if (!e.isTransient) {
          _set(
            id,
            (t) => t.copyWith(status: TransferStatus.failed, errorCode: e.code ?? e.kind.name),
            save: true,
          );
          return;
        }
        final attempts = (t.bytesDone > before ? 0 : t.attempts) + 1;
        if (attempts > retryDelays.length) {
          final stalled = t.kind == TransferKind.upload ? 'upload_stalled' : 'download_stalled';
          _set(
            id,
            (t) =>
                t.copyWith(status: TransferStatus.failed, attempts: attempts, errorCode: stalled),
            save: true,
          );
          return;
        }
        _set(id, (t) => t.copyWith(attempts: attempts), save: true);
        await _wait(run, retryDelays[attempts - 1]);
        if (!_current(id, run)) {
          return;
        }
      } on FileSystemException {
        if (_current(id, run)) {
          _set(
            id,
            (t) => t.copyWith(status: TransferStatus.failed, errorCode: 'file_unreadable'),
            save: true,
          );
        }
        return;
      } on Object {
        // A bug or a platform failure: failed (Retry starts it again) rather than running
        // forever, and still thrown so the error reaches the logs.
        if (_current(id, run)) {
          _failUnexpected(id);
        }
        rethrow;
      }
    }
  }

  void _failUnexpected(String id) => _set(
    id,
    (t) => t.copyWith(status: TransferStatus.failed, errorCode: 'unexpected'),
    save: true,
  );

  Future<void> _upload(String id, _Run run) async {
    var upload = await _uploadFor(id);
    if (!_current(id, run)) {
      return;
    }
    final t = _byId[id]!;
    if (_background && !upload.finished) {
      await _platform.backgroundTransfers.enqueueUpload(
        UploadTask(
          id: id,
          localPath: t.localPath,
          uploadUrl: upload.url,
          size: upload.length,
          offset: upload.offset,
          displayName: t.name,
        ),
      );
      return; // the platform's updates take it from here
    }
    if (!upload.finished) {
      upload = await _api.uploads.send(
        upload,
        t.localPath,
        chunkSize: chunkSize,
        cancel: run.cancel,
        onProgress: (sent, total) {
          if (_current(id, run)) {
            _set(
              id,
              (t) => t.copyWith(bytesDone: sent, bytesTotal: total),
              save: _progressDue(id),
            );
          }
        },
      );
    }
    if (_current(id, run)) {
      _set(
        id,
        (t) => t.copyWith(
          status: TransferStatus.completed,
          bytesDone: upload.length,
          bytesTotal: upload.length,
          fileId: upload.fileId,
          versionId: upload.versionId,
          attempts: 0,
        ),
        save: true,
      );
      await _letGoOfSource(t);
    }
  }

  /// Deletes an upload's source that was a copy made for the pick (and its folder in the cache,
  /// once empty); the user's own files stay. Failing to is no reason to fail the transfer.
  Future<void> _letGoOfSource(Transfer t) async {
    if (t.kind != TransferKind.upload || !t.temporarySource) {
      return;
    }
    try {
      await deleteDownload(t.localPath);
    } on FileSystemException {
      // Gone already, or held open by the platform: the cache is the system's to clear.
    }
  }

  /// The upload of the transfer as the server has it: created (and saved before any byte) when
  /// it has no URL yet or the server forgot it, else its status.
  Future<TusUpload> _uploadFor(String id) async {
    final t = _byId[id]!;
    final url = t.uploadUrl;
    if (url != null) {
      try {
        final status = await _api.uploads.status(url);
        _set(id, (t) => t.copyWith(bytesDone: status.offset));
        return status;
      } on SfmApiException catch (e) {
        if (e.code != 'upload_not_found') {
          rethrow;
        }
      }
    }
    final parentId = t.parentId;
    if (parentId == null) {
      // A file of a folder that could not be made: without a parent the server would put it in
      // the root, on top of any file of the same name there.
      throw const SfmApiException(SfmErrorKind.conflict, code: 'name_conflict');
    }
    final length = await File(t.localPath).length();
    final created = await _api.uploads.create(
      name: t.name,
      length: length,
      parentId: parentId,
      clientMTime: t.clientMTime,
      onConflict: t.onConflict,
    );
    _set(
      id,
      (t) => t.copyWith(
        uploadUrl: created.url,
        bytesDone: 0,
        bytesTotal: length,
        fileId: created.fileId,
        versionId: created.versionId,
      ),
      save: true,
    );
    return created;
  }

  Future<void> _download(String id, _Run run) async {
    final fileId = _byId[id]!.fileId!;
    var file = _sources[id] ?? await _fetch(fileId);
    if (!_current(id, run)) {
      return;
    }
    await _keepVersion(id, file);
    if (_background) {
      final t = _byId[id]!;
      await _platform.backgroundTransfers.enqueueDownload(
        DownloadTask(
          id: id,
          url: file.contentUrl,
          destinationPath: t.localPath,
          displayName: t.name,
        ),
      );
      return;
    }
    Future<void> get(SfmFile file) => _api.files.downloadTo(
      file.contentUrl,
      _byId[id]!.localPath,
      etag: file.sha256,
      cancel: run.cancel,
      onProgress: (received, total) {
        if (_current(id, run)) {
          _set(
            id,
            (t) => t.copyWith(bytesDone: received, bytesTotal: total < 0 ? t.bytesTotal : total),
            save: _progressDue(id),
          );
        }
      },
    );
    try {
      await get(file);
    } on SfmApiException catch (e) {
      if (e.kind != SfmErrorKind.unauthenticated) {
        rethrow;
      }
      file = await _fetch(fileId); // the signed URL expired (6 h): once more with a new one
      await _keepVersion(id, file);
      await get(file);
    }
    if (_current(id, run)) {
      await _finishDownload(id);
    }
  }

  /// A file fetched again (after a restart, or for a new signed URL) may have a new version: its
  /// content URL serves that one, and If-Range with its sha256 would continue the old version's
  /// part with it. The download starts over for the new version instead: in the cache at the new
  /// version's place, elsewhere at the same path.
  Future<void> _keepVersion(String id, SfmFile file) async {
    final t = _byId[id]!;
    if (file.versionId == t.versionId) {
      return;
    }
    final path = t.toCache
        ? await _cache.downloadTarget(_serverId, file.id, file.versionId, file.name)
        : t.localPath;
    if (t.toCache) {
      await deleteDownload(t.localPath); // and the old version's directory
    } else if (await File(t.localPath).exists()) {
      await File(t.localPath).delete(); // only the part: the folder is the user's
    }
    _set(
      id,
      (t) => t.copyWith(
        localPath: path,
        versionId: file.versionId,
        bytesDone: 0,
        bytesTotal: file.size,
      ),
      save: true,
    );
  }

  Future<SfmFile> _fetch(String fileId) async {
    final file = fileFromApi(await _api.files.file(fileId), _api.baseUrl);
    return file;
  }

  Future<void> _finishDownload(String id) async {
    final t = _byId[id]!;
    if (t.toCache) {
      await _cache.recordDownload(_serverId, t.fileId!, t.versionId!, t.bytesTotal);
    }
    _set(
      id,
      (t) => t.copyWith(status: TransferStatus.completed, bytesDone: t.bytesTotal, attempts: 0),
      save: true,
    );
  }

  /// A background transfer's news: its status, bytes, file and error code.
  void _onUpdate(TransferUpdate u) {
    final t = _byId[u.taskId];
    if (t == null || t.finished || t.status == TransferStatus.paused) {
      return;
    }
    final status = switch (u.state) {
      // Waiting in the system's queue is still handed over, not waiting in ours.
      TransferState.queued || TransferState.running => TransferStatus.running,
      TransferState.completed => TransferStatus.completed,
      TransferState.failed => TransferStatus.failed,
      TransferState.canceled => TransferStatus.canceled,
    };
    if (status == TransferStatus.completed && t.kind == TransferKind.download) {
      _set(u.taskId, (t) => t.copyWith(bytesDone: u.bytesDone, bytesTotal: u.bytesTotal));
      unawaited(
        _finishDownload(u.taskId).catchError((Object e, StackTrace s) {
          _failUnexpected(u.taskId);
          Error.throwWithStackTrace(e, s); // for the logs, as in _drive
        }),
      );
      return;
    }
    _set(
      u.taskId,
      (t) => t.copyWith(
        status: status,
        bytesDone: u.bytesDone,
        bytesTotal: u.bytesTotal,
        fileId: u.fileId ?? t.fileId,
        errorCode: u.errorCode,
      ),
      save: status != t.status || _progressDue(u.taskId),
    );
    if (status == TransferStatus.completed || status == TransferStatus.canceled) {
      unawaited(_letGoOfSource(t));
    }
  }

  bool _current(String id, _Run run) => !_disposed && identical(_runs[id], run);

  void _stop(String id) => _runs.remove(id)?.stop();

  Future<void> _wait(_Run run, Duration d) async {
    final waited = run.wait = Completer<void>();
    final timer = Timer(d, () {
      if (!waited.isCompleted) {
        waited.complete();
      }
    });
    await waited.future;
    timer.cancel();
  }

  void _set(String id, Transfer Function(Transfer t) change, {bool save = false}) {
    final t = _byId[id];
    if (t == null || _disposed) {
      return;
    }
    final next = _byId[id] = change(t);
    if (save) {
      _save(next);
    }
    _emit();
  }

  bool _progressDue(String id) {
    final last = _savedAt[id];
    return last == null || _now().difference(last) >= _progressSaves;
  }

  void _save(Transfer t) {
    _savedAt[t.id] = _now();
    final json = jsonEncode(t.toJson());
    _saving = _saving.then((_) => _cache.saveTransfer(_serverId, t.id, json));
  }

  void _emit() {
    if (!_changes.isClosed) {
      _changes.add(current);
    }
  }
}

String _dirname(String relativePath) {
  final slash = relativePath.lastIndexOf('/');
  return slash < 0 ? '' : relativePath.substring(0, slash);
}

String _basename(String relativePath) => relativePath.substring(relativePath.lastIndexOf('/') + 1);
