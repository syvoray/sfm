// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:convert';
import 'dart:math';
import 'dart:typed_data';

import '../wav.dart';
import 'fake_files.dart';
import 'fake_multipart.dart';
import 'fake_router.dart';
import 'fake_server.dart';

/// A note of the fake server, text or voice.
class FakeNote {
  FakeNote._({
    required this.id,
    required this.nodeId,
    required this.spaceId,
    required this.authorId,
    required this.kind,
    required this.text,
    required this.createdAt,
    this.transcriptStatus,
    this.durationMs,
    this.audio,
    this.mime,
    this.language,
  }) : updatedAt = createdAt;

  final String id;
  final String nodeId;
  final String spaceId;
  final String authorId;
  final String kind; // text | voice
  String text;
  String? transcriptStatus; // voice: pending | done | failed | no_model
  final int? durationMs;
  final List<int>? audio; // as received in the multipart
  final String? mime;
  String? language;
  final DateTime createdAt;
  DateTime updatedAt;
}

const _maxNoteChars = 20000;

/// A language tag as P05 takes it: BCP 47 subtags of letters and digits, up to 64 bytes.
final _languageTag = RegExp(r'^[A-Za-z]{2,8}(?:[-_][A-Za-z0-9]{1,8})*$');

/// The notes of the files (P05): text notes, voice notes as WAV recordings the worker transcribes,
/// and the recordings served by a signed URL.
class FakeNotes {
  FakeNotes(this._server);

  final SfmFakeServer _server;
  final Random _random = Random();
  final Map<String, FakeNote> _notes = {}; // in creation order
  final Map<String, String> _audioTokens = {}; // t token → note id
  int _tokens = 0;

  /// True: a new voice note starts "pending"; false: "no_model".
  bool asrBound = true;

  /// The longest recording taken; also server-info's limits.note_max_duration_ms.
  int maxNoteDurationMs = 600000;

  FakeFiles get _files => _server.files;

  void register(FakeRouter router) {
    void route(
      String method,
      String pattern,
      FakeResponse Function(FakeRequest r, Map<String, String> p, FakeCaller c) handler,
    ) => router.add(method, pattern, (r, p) => _server.authorized(r, (c) => handler(r, p, c)));

    route('GET', '/v1/files/{id}/notes', _list);
    route('POST', '/v1/files/{id}/notes', _create);
    route('PATCH', '/v1/notes/{id}', _update);
    route('DELETE', '/v1/notes/{id}', _delete);
    router.add('GET', '/v1/notes/{id}/audio', _audio);
  }

  FakeNote? note(String id) => _notes[id];

  /// Oldest first.
  List<FakeNote> notesOf(String fileId) => [
    for (final n in _notes.values)
      if (n.nodeId == fileId) n,
  ];

  int countOf(String fileId) => _notes.values.where((n) => n.nodeId == fileId).length;

  /// What the worker does when the transcription ends: text, transcript_status done, and a
  /// note.updated event.
  void finishTranscription(String noteId, String text, {String language = 'pt'}) {
    final n = _voice(noteId)
      ..text = text
      ..transcriptStatus = 'done'
      ..language = language
      ..updatedAt = _server.now;
    _updated(n);
  }

  void failTranscription(String noteId) {
    final n = _voice(noteId)
      ..transcriptStatus = 'failed'
      ..updatedAt = _server.now;
    _updated(n);
  }

  FakeNote _voice(String noteId) {
    final n = _notes[noteId];
    if (n == null || n.kind != 'voice') {
      throw StateError('$noteId is not a voice note of the fake server');
    }
    return n;
  }

  // Routes.

  /// The file of a route, or the problem to answer.
  (FakeNode?, FakeResponse?) _file(FakeCaller c, String id) {
    final node = _files.visibleTo(c, id);
    if (node == null || node.trashed) {
      return (null, FakeResponse.problem(404, 'file_not_found', detail: 'no such file'));
    }
    if (node.kind != 'file') {
      return (null, FakeResponse.problem(422, 'not_a_file', detail: 'notes go on files'));
    }
    return (node, null);
  }

  FakeResponse _list(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final (node, problem) = _file(c, p['id']!);
    if (node == null) {
      return problem!;
    }
    final query = r.uri.queryParameters;
    final limit = (int.tryParse(query['limit'] ?? '') ?? 50).clamp(1, 100);
    final from = int.tryParse(query['cursor'] ?? '') ?? 0;
    final all = notesOf(node.id);
    final page = all.skip(from).take(limit).toList();
    final next = from + page.length;
    return FakeResponse.json(200, {
      'items': [for (final n in page) _json(n)],
      'next_cursor': next < all.length ? '$next' : null,
    });
  }

  FakeResponse _create(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final (node, problem) = _file(c, p['id']!);
    if (node == null) {
      return problem!;
    }
    final boundary = multipartBoundary(r.header('content-type'));
    final FakeNote note;
    if (boundary == null) {
      final text = r.jsonObject()?['text'];
      if (text is! String) {
        return FakeResponse.badRequest();
      }
      final refused = _textProblem(text);
      if (refused != null) {
        return refused;
      }
      note = _new(node, c, kind: 'text', text: text.trim());
    } else {
      final parts = parseMultipart(r.body, boundary);
      final audio = parts.where((part) => part.name == 'audio').firstOrNull;
      if (audio == null) {
        return FakeResponse.problem(422, 'missing_audio', detail: 'the part "audio" is missing');
      }
      String? language;
      final tag = parts.where((part) => part.name == 'language').firstOrNull;
      if (tag != null) {
        language = _canonical(utf8.decode(tag.bytes, allowMalformed: true).trim());
        if (language == null) {
          return FakeResponse.problem(422, 'invalid_language');
        }
      }
      final duration = wavDuration(audio.bytes);
      if (duration == null) {
        return FakeResponse.problem(
          422,
          'audio_unreadable',
          detail: 'the recording is not a 16-bit PCM WAV',
        );
      }
      if (duration.inMilliseconds > maxNoteDurationMs) {
        return FakeResponse.problem(422, 'recording_too_long');
      }
      note = _new(
        node,
        c,
        kind: 'voice',
        text: '',
        transcriptStatus: asrBound ? 'pending' : 'no_model',
        durationMs: duration.inMilliseconds,
        audio: audio.bytes,
        mime: audio.contentType ?? 'application/octet-stream',
        language: language,
      );
    }
    _notes[note.id] = note;
    _updated(note);
    return FakeResponse.json(201, _json(note));
  }

  FakeResponse _update(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final (note, problem) = _own(c, p['id']!);
    if (note == null) {
      return problem!;
    }
    final text = r.jsonObject()?['text'];
    if (text is! String) {
      return FakeResponse.badRequest();
    }
    final refused = _textProblem(text);
    if (refused != null) {
      return refused;
    }
    note
      ..text = text.trim()
      ..updatedAt = _server.now;
    _updated(note);
    return FakeResponse.json(200, _json(note));
  }

  FakeResponse _delete(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final (note, problem) = _own(c, p['id']!);
    if (note == null) {
      return problem!;
    }
    _notes.remove(note.id);
    _updated(note);
    return FakeResponse(204);
  }

  /// The recording, by bearer or by the t of that very note.
  Future<FakeResponse> _audio(FakeRequest r, Map<String, String> p) async {
    final t = r.uri.queryParameters['t'];
    if (t != null && r.header('authorization') == null) {
      final note = _notes[p['id']];
      if (note == null || note.audio == null || _audioTokens[t] != note.id) {
        return _noteNotFound();
      }
      return _serve(r, note);
    }
    return _server.authorized(r, (c) {
      final note = _visible(c, p['id']!);
      return note == null || note.audio == null ? _noteNotFound() : _serve(r, note);
    });
  }

  FakeResponse _serve(FakeRequest r, FakeNote note) => _files.serveBytes(
    r,
    Uint8List.fromList(note.audio!),
    etag: '"${note.id}"',
    headers: {'content-type': note.mime ?? 'application/octet-stream'},
  );

  // State and JSON.

  FakeNote _new(
    FakeNode node,
    FakeCaller c, {
    required String kind,
    required String text,
    String? transcriptStatus,
    int? durationMs,
    List<int>? audio,
    String? mime,
    String? language,
  }) => FakeNote._(
    id: _uuid(),
    nodeId: node.id,
    spaceId: node.spaceId,
    authorId: c.account.id,
    kind: kind,
    text: text,
    createdAt: _server.now,
    transcriptStatus: transcriptStatus,
    durationMs: durationMs,
    audio: audio,
    mime: mime,
    language: language,
  );

  FakeNote? _visible(FakeCaller c, String id) {
    final note = _notes[id];
    return note != null && note.spaceId == c.account.spaceId ? note : null;
  }

  /// A note the caller wrote, or the problem to answer.
  (FakeNote?, FakeResponse?) _own(FakeCaller c, String id) {
    final note = _visible(c, id);
    if (note == null) {
      return (null, _noteNotFound());
    }
    if (note.authorId != c.account.id) {
      return (
        null,
        FakeResponse.problem(403, 'not_note_author', detail: 'only its author changes a note'),
      );
    }
    return (note, null);
  }

  FakeResponse? _textProblem(String text) {
    if (text.trim().isEmpty) {
      return FakeResponse.problem(422, 'empty_note', detail: 'the note is empty');
    }
    if (text.length > _maxNoteChars) {
      return FakeResponse.problem(422, 'note_too_long');
    }
    return null;
  }

  Map<String, Object?> _json(FakeNote n) => {
    'id': n.id,
    'node_id': n.nodeId,
    'author_id': n.authorId,
    'kind': n.kind,
    'text': n.text,
    'transcript_status': ?n.transcriptStatus,
    'duration_ms': ?n.durationMs,
    if (n.kind == 'voice') 'audio_url': '/v1/notes/${n.id}/audio?t=${_token(n)}',
    'created_at': n.createdAt.toIso8601String(),
    'updated_at': n.updatedAt.toIso8601String(),
  };

  /// A new t token that opens this note's recording, as a content_url's opens one version.
  String _token(FakeNote n) {
    final token = 'nt${++_tokens}';
    _audioTokens[token] = n.id;
    return token;
  }

  void _updated(FakeNote n) => _server.events.toSpace(n.spaceId, 'note.updated', {
    'node_id': n.nodeId,
    'note_id': n.id,
    'transcript_status': n.transcriptStatus ?? '',
  });

  String _uuid() {
    final bytes = List<int>.generate(16, (_) => _random.nextInt(256));
    bytes[6] = (bytes[6] & 0x0f) | 0x40;
    bytes[8] = (bytes[8] & 0x3f) | 0x80;
    final hex = bytes.map((b) => b.toRadixString(16).padLeft(2, '0')).join();
    return '${hex.substring(0, 8)}-${hex.substring(8, 12)}-${hex.substring(12, 16)}-'
        '${hex.substring(16, 20)}-${hex.substring(20)}';
  }
}

FakeResponse _noteNotFound() => FakeResponse.problem(404, 'note_not_found', detail: 'no such note');

/// The canonical form of a language tag (pt_br becomes pt-BR); null when it is not one.
String? _canonical(String tag) {
  if (tag.isEmpty || utf8.encode(tag).length > 64 || !_languageTag.hasMatch(tag)) {
    return null;
  }
  final subtags = tag.split(RegExp('[-_]'));
  return [
    subtags.first.toLowerCase(),
    for (final s in subtags.skip(1))
      s.length == 2 || (s.length == 3 && int.tryParse(s) != null)
          ? s
                .toUpperCase() // a region
          : s.length == 4
          ? '${s[0].toUpperCase()}${s.substring(1).toLowerCase()}' // a script
          : s.toLowerCase(),
  ].join('-');
}
