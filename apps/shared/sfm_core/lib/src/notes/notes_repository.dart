// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';
import 'dart:isolate';

import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/wav.dart';

import '../ai_mapping.dart';
import '../ai_models.dart';
import '../cache/local_cache.dart';
import '../repositories/fresh.dart';

/// The notes of the files, their recordings kept on the device, and the waveform of a recording.
class NotesRepository {
  NotesRepository({required this._api, required this._cache, required this._serverId});

  final SfmApi _api;
  final LocalCache _cache;
  final String _serverId;

  /// Every page, oldest first; kept in the cache entry `notes:<fileId>`; offline, the copy.
  Future<List<SfmNote>> list(String fileId) async => (await freshOrCached(
    cache: _cache,
    serverId: _serverId,
    key: 'notes:$fileId',
    fetch: () => _api.notes.list(fileId),
    fromApi: _notes,
    fromJson: (json) => _notes(ApiNotePage.fromJson(json).items),
  )).value;

  Future<SfmNote> addText(String fileId, String text) async =>
      noteFromApi(await _api.notes.addText(fileId, text), _api.baseUrl);

  /// Uploads a WAV recording and keeps it in the downloads cache as the note's audio, so it plays
  /// without downloading.
  Future<SfmNote> addVoice(
    String fileId,
    String wavPath, {
    void Function(int sent, int total)? onProgress,
  }) async {
    final note = noteFromApi(
      await _api.notes.addVoice(fileId, wavPath, onProgress: onProgress),
      _api.baseUrl,
    );
    // The note is stored: the local copy only spares a download (localAudio makes one when it is
    // missing), so a failure to keep it, a full disk say, must not look like a failed upload,
    // which would be sent again and stored twice.
    try {
      final target = await _cache.downloadTarget(_serverId, note.id, 'audio', 'note.wav');
      final copy = await File(wavPath).copy(target);
      await _cache.recordDownload(_serverId, note.id, 'audio', await copy.length());
    } on Exception {
      // Downloaded when it is first played.
    }
    return note;
  }

  Future<SfmNote> update(String noteId, String text) async =>
      noteFromApi(await _api.notes.update(noteId, text), _api.baseUrl);

  Future<void> delete(String noteId) => _api.notes.delete(noteId);

  /// A local copy of a voice note's recording: the cached one, or a download of audioUrl recorded
  /// in the cache under (serverId, note id, "audio"). StateError for a text note.
  Future<String> localAudio(SfmNote note) async {
    final url = note.audioUrl;
    if (!note.isVoice || url == null) {
      throw StateError('a text note has no recording');
    }
    final cached = await _cache.downloadedPath(_serverId, note.id, 'audio');
    if (cached != null) {
      return cached;
    }
    final target = await _cache.downloadTarget(_serverId, note.id, 'audio', 'note.wav');
    await _api.files.downloadTo(url, target); // the signed URL is the credential
    await _cache.recordDownload(_serverId, note.id, 'audio', await File(target).length());
    return target;
  }

  /// wavPeaks of the file, computed off the UI isolate; null when it is not a 16-bit PCM WAV.
  Future<List<double>?> waveform(String path, {int buckets = 48}) =>
      Isolate.run(() => wavPeaks(File(path).readAsBytesSync(), buckets: buckets));

  List<SfmNote> _notes(List<ApiNote> notes) => [
    for (final n in notes) noteFromApi(n, _api.baseUrl),
  ];
}
