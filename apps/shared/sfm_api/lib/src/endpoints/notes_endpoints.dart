// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:dio/dio.dart';

import '../api.dart';
import '../generated/generated.dart';

/// The notes of a file: text, and voice recordings the server transcribes.
class NotesEndpoints {
  NotesEndpoints(this._api);

  final SfmApi _api;

  NotesApi get _notes => NotesApi(_api.authed);

  /// Every page, oldest first.
  Future<List<ApiNote>> list(String fileId) async {
    final notes = <ApiNote>[];
    String? cursor;
    do {
      final page = await _api.call(() => _notes.listFileNotes(id: fileId, cursor: cursor));
      notes.addAll(page.items);
      cursor = page.nextCursor;
    } while (cursor != null);
    return notes;
  }

  Future<ApiNote> addText(String fileId, String text) => _api.call(
    () => _notes.createFileNote(
      id: fileId,
      apiNoteText: ApiNoteText(text: text),
    ),
  );

  /// multipart/form-data with the part "language" (when given) before the part "audio" (file name
  /// "note.wav" for audio/wav, the given content type), streamed from path. Marked so that the
  /// token refresh never replays the body: a FormData sent once cannot be sent again.
  Future<ApiNote> addVoice(
    String fileId,
    String path, {
    String contentType = 'audio/wav',
    String? language,
    void Function(int sent, int total)? onProgress,
    CancelToken? cancel,
  }) async {
    final form = FormData();
    if (language != null) {
      form.fields.add(MapEntry('language', language));
    }
    form.files.add(
      MapEntry(
        'audio',
        await MultipartFile.fromFile(
          path,
          filename: _fileName(contentType),
          contentType: DioMediaType.parse(contentType),
        ),
      ),
    );
    final json = await _api.call(
      () => _api.authed.post<Map<String, Object?>>(
        '/v1/files/${Uri.encodeComponent(fileId)}/notes',
        data: form,
        options: Options(extra: {'sfm.retried': true}),
        onSendProgress: onProgress,
        cancelToken: cancel,
      ),
    );
    return ApiNote.fromJson(json);
  }

  Future<ApiNote> update(String noteId, String text) => _api.call(
    () => _notes.updateNote(
      id: noteId,
      apiNoteText: ApiNoteText(text: text),
    ),
  );

  Future<void> delete(String noteId) => _api.call(() => _notes.deleteNote(id: noteId));

  /// The absolute signed URL of a voice note's recording (audio_url resolved against baseUrl).
  /// StateError for a text note.
  Uri audioUri(ApiNote note) {
    final url = note.audioUrl;
    if (note.kind != ApiNoteKindEnum.NoteKindVoice || url == null) {
      throw StateError('a text note has no recording');
    }
    return _api.resolve(url);
  }
}

/// The name the recording goes with: the server reads the content type, the name is for people.
String _fileName(String contentType) => switch (contentType.split(';').first.trim()) {
  'audio/wav' || 'audio/x-wav' || 'audio/wave' => 'note.wav',
  'audio/mp4' || 'audio/m4a' || 'audio/aac' => 'note.m4a',
  'audio/ogg' || 'audio/opus' => 'note.ogg',
  'audio/mpeg' => 'note.mp3',
  _ => 'note',
};
