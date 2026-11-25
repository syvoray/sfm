// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import '../generated/generated.dart';
import 'fake_files.dart';
import 'fake_router.dart';
import 'fake_server.dart';

/// The taxonomy of spec §10: its 13 stable keys, with English labels.
const List<Map<String, Object?>> fakeTaxonomy = [
  {'key': 'finance', 'label': 'Finance'},
  {'key': 'legal', 'label': 'Legal'},
  {'key': 'identity', 'label': 'Identity'},
  {'key': 'work', 'label': 'Work'},
  {'key': 'education', 'label': 'Education'},
  {'key': 'health', 'label': 'Health'},
  {'key': 'home', 'label': 'Home'},
  {'key': 'travel', 'label': 'Travel'},
  {'key': 'personal', 'label': 'Personal'},
  {'key': 'media', 'label': 'Media'},
  {'key': 'tech', 'label': 'Technology'},
  {'key': 'reference', 'label': 'Reference'},
  {'key': 'other', 'label': 'Other'},
];

/// The fields a correction can carry, as the analysis names them.
const _correctable = ['title', 'summary', 'category', 'doc_type', 'suggested_name'];

final _taxonomyKey = RegExp(r'^[a-z][a-z0-9_]{0,31}$');

/// What P05 tells about files (analysis, extracted text, transcript), their reanalysis, one by
/// one and in mass, and the taxonomy.
class FakeInsights {
  FakeInsights(this._server);

  final SfmFakeServer _server;
  final Map<String, Map<String, Object?>> _analyses = {}; // file id → Analysis JSON
  final Map<String, Map<String, Object?>> _texts = {}; // file id → ExtractedText JSON
  final Map<String, Map<String, Object?>> _transcripts = {}; // file id → Transcript JSON

  /// `<fileId>:analysis` or `<fileId>:all`, in order.
  final List<String> reanalyzed = [];

  /// The input tokens POST /v1/admin/reanalyze estimates per file.
  int reanalyzeTokensPerFile = 2000;

  List<Map<String, Object?>> taxonomy = fakeTaxonomy;

  FakeFiles get _files => _server.files;

  void register(FakeRouter router) {
    void route(
      String method,
      String pattern,
      FakeResponse Function(FakeRequest r, Map<String, String> p, FakeCaller c) handler, {
      bool admin = false,
    }) => router.add(
      method,
      pattern,
      (r, p) => _server.authorized(r, (c) => handler(r, p, c), admin: admin),
    );

    route('GET', '/v1/files/{id}/text', (r, p, c) => _get(c, p['id']!, _texts, 'text'));
    route(
      'GET',
      '/v1/files/{id}/transcript',
      (r, p, c) => _get(c, p['id']!, _transcripts, 'transcript'),
    );
    route('PATCH', '/v1/files/{id}/analysis', _correct);
    route('POST', '/v1/files/{id}/reanalyze', _reanalyze);
    route('POST', '/v1/admin/reanalyze', _reanalyzeFiles, admin: true);
    route('GET', '/v1/taxonomy', (r, p, c) => FakeResponse.json(200, {'categories': taxonomy}));
    route('PUT', '/v1/admin/taxonomy', _replaceTaxonomy, admin: true);
  }

  /// The analysis of a file, for its File JSON; null without one.
  ApiAnalysis? analysisFor(String fileId) {
    final json = _analyses[fileId];
    return json == null ? null : ApiAnalysis.fromJson(json);
  }

  /// The Analysis JSON; also sets the file's category.
  void setAnalysis(String fileId, Map<String, Object?> analysis) {
    _analyses[fileId] = Map.of(analysis);
    _files.setCategory(fileId, analysis['category'] as String?);
  }

  /// The text of each page; the pages in needsVision (1-based) are scanned ones that wait for the
  /// vision model.
  void setExtractedText(
    String fileId,
    List<String> pages, {
    bool truncated = false,
    Set<int> needsVision = const {},
  }) => _texts[fileId] = {
    'pages': [
      for (final (i, text) in pages.indexed)
        {'page': i + 1, 'text': text, 'needs_vision': needsVision.contains(i + 1)},
    ],
    'truncated': truncated,
  };

  void setTranscript(
    String fileId,
    List<(int startMs, int endMs, String text)> segments, {
    String language = 'pt',
  }) => _transcripts[fileId] = {
    'language': language,
    'segments': [
      for (final (start, end, text) in segments) {'start_ms': start, 'end_ms': end, 'text': text},
    ],
  };

  /// The file of a route, or the problem to answer: 404 for one the caller cannot see, 422 for a
  /// folder.
  (FakeNode?, FakeResponse?) _file(FakeCaller c, String id) {
    final node = _files.visibleTo(c, id);
    if (node == null || node.trashed) {
      return (null, FakeResponse.problem(404, 'file_not_found', detail: 'no such file'));
    }
    if (node.kind != 'file') {
      return (null, FakeResponse.problem(422, 'not_a_file', detail: 'a folder has no content'));
    }
    return (node, null);
  }

  FakeResponse _get(FakeCaller c, String id, Map<String, Map<String, Object?>> store, String what) {
    final (node, problem) = _file(c, id);
    if (node == null) {
      return problem!;
    }
    final json = store[node.id];
    return json == null
        ? FakeResponse.problem(404, '${what}_not_available', detail: 'the file has no $what yet')
        : FakeResponse.json(200, json);
  }

  FakeResponse _correct(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final (node, problem) = _file(c, p['id']!);
    if (node == null) {
      return problem!;
    }
    final body = r.jsonObject();
    if (body == null) {
      return FakeResponse.badRequest();
    }
    final fields = {
      for (final field in _correctable)
        if (body[field] != null) field: body[field],
    };
    if (fields.isEmpty) {
      return FakeResponse.problem(422, 'empty_correction', detail: 'nothing to correct');
    }
    if (fields.values.any((v) => v is! String)) {
      return FakeResponse.badRequest();
    }
    final category = fields['category'];
    if (category != null && !taxonomy.any((t) => t['key'] == category)) {
      return FakeResponse.problem(422, 'unknown_category');
    }
    if (fields['suggested_name'] case final String name when name.isNotEmpty) {
      return FakeResponse.problem(
        422,
        'invalid_suggested_name',
        detail: 'a suggested name can only be dismissed',
      );
    }
    final analysis = _analyses[node.id] ?? _empty(node.id);
    final userFields = {...(analysis['user_fields']! as List<Object?>).cast<String>()};
    analysis
      ..addAll(fields)
      ..['user_fields'] = ({...userFields, ...fields.keys}.toList()..sort())
      ..['updated_at'] = _server.now.toIso8601String();
    _analyses[node.id] = analysis;
    if (category != null) {
      _files.setCategory(node.id, category as String);
    }
    return FakeResponse.json(200, analysis);
  }

  /// An analysis the user starts by correcting a file the AI has not analyzed.
  Map<String, Object?> _empty(String fileId) => {
    'version_id': _files.versionOf(fileId),
    'title': '',
    'summary': '',
    'category': '',
    'doc_type': '',
    'language': '',
    'entities': {
      'people': <Object?>[],
      'organizations': <Object?>[],
      'places': <Object?>[],
      'products': <Object?>[],
    },
    'key_dates': <Object?>[],
    'amounts': <Object?>[],
    'sensitivity': 'none',
    'suggested_name': '',
    'confidence': 0.0,
    'model': '',
    'user_fields': <Object?>[],
    'updated_at': _server.now.toIso8601String(),
  };

  FakeResponse _reanalyze(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final (node, problem) = _file(c, p['id']!);
    if (node == null) {
      return problem!;
    }
    final scope = r.jsonObject()?['scope'] ?? 'analysis';
    if (scope != 'analysis' && scope != 'all') {
      return FakeResponse.problem(422, 'invalid_scope');
    }
    reanalyzed.add('${node.id}:$scope');
    _server.events.toSpace(node.spaceId, 'pipeline.progress', {
      'node_id': node.id,
      'version_id': _files.versionOf(node.id),
      'status': 'processing',
      'stages': {
        scope == 'all' ? 'extract_text' : 'analyze': {
          'state': 'pending',
          'updated_at': _server.now.toIso8601String(),
        },
      },
    });
    return FakeResponse(202);
  }

  FakeResponse _reanalyzeFiles(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final body = r.jsonObject() ?? const <String, Object?>{};
    final spaceId = body['space_id'] as String?;
    final category = body['category'] as String?;
    final files = _files
        .liveFiles(spaceId: spaceId)
        .where((n) => category == null || _files.categoryOf(n.id) == category)
        .toList();
    final estimate = {
      'files': files.length,
      'calls': files.length,
      'input_tokens': files.length * reanalyzeTokensPerFile,
      'external': _server.ai.chatIsExternal(),
    };
    if (body['dry_run'] != false) {
      return FakeResponse.json(200, estimate); // the contract's default: estimate only
    }
    reanalyzed.addAll([for (final n in files) '${n.id}:analysis']);
    return FakeResponse.json(202, {...estimate, 'queued': files.length});
  }

  FakeResponse _replaceTaxonomy(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final categories = r.jsonObject()?['categories'];
    FakeResponse invalid(String detail) =>
        FakeResponse.problem(422, 'invalid_taxonomy', detail: detail);
    if (categories is! List<Object?> || categories.isEmpty) {
      return invalid('the taxonomy needs at least one category');
    }
    final keys = <String>{};
    final stored = <Map<String, Object?>>[];
    for (final item in categories) {
      final key = item is Map<String, Object?> ? item['key'] : null;
      final label = item is Map<String, Object?> ? item['label'] : null;
      if (key is! String || !_taxonomyKey.hasMatch(key) || !keys.add(key)) {
        return invalid('keys are unique and match ^[a-z][a-z0-9_]{0,31}\$');
      }
      if (label is! String || label.trim().isEmpty) {
        return invalid('every category needs a label');
      }
      stored.add({
        'key': key,
        'label': label.trim(),
        if ((item! as Map<String, Object?>)['description'] case final String d) 'description': d,
      });
    }
    taxonomy = stored;
    return FakeResponse.json(200, {'categories': taxonomy});
  }
}
