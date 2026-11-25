// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'fake_files.dart';
import 'fake_router.dart';
import 'fake_server.dart';

/// A piece of a file's content the search finds: the text of a page, of a stretch of a recording,
/// or of what a frame shows.
class FakeChunk {
  const FakeChunk({required this.kind, required this.text, this.page, this.startMs, this.endMs});

  final String kind; // content | transcript | visual
  final String text;
  final int? page;
  final int? startMs;
  final int? endMs;
}

/// The index of a fake server by default: ready, all covered, one active scalar target.
const Map<String, Object?> fakeIndexReady = {
  'state': 'ready',
  'coverage': 1.0,
  'targets': [
    {
      'id': '018f3b5e-7c1a-7000-8000-0000000000aa',
      'state': 'active',
      'fingerprint': 'fake-embed:1024',
      'embed_model': 'fake-embed',
      'dimension': 1024,
      'quantization': 'scalar',
      'coverage': 1.0,
      'points': 10,
      'dense_points': 10,
      'cursor_lag': 0,
      'filled': true,
      'dense_blocked': false,
      'created_at': '2026-11-22T00:00:00Z',
      'activated_at': '2026-11-22T00:00:00Z',
    },
  ],
  'estimate': {'points': 10, 'tokens': 4000, 'calls': 1},
};

final _words = RegExp(r'[\p{L}\p{N}]+', unicode: true);

/// The kinds of match, in the order a tie between equal scores is broken.
const _kindOrder = ['content', 'transcript', 'visual', 'note', 'card'];

/// One text of a file the search looks at.
class FakeCandidate {
  FakeCandidate(this.chunkId, this.kind, this.text, this.locator, this.order);

  final String chunkId;
  final String kind;
  final String text;
  final Map<String, Object?> locator;
  final int order; // as given
}

/// A file the search found: its best score and its best matches, up to three.
typedef FakeHit = ({
  FakeNode node,
  double score,
  List<({FakeCandidate match, double score})> matches,
});

/// Search, suggestions, similar files, the index and the queue (P06, P02 part B), over words: a
/// text matches when it holds a word of the query, and scores the share of the query's words it
/// holds.
class FakeSearch {
  FakeSearch(this._server);

  final SfmFakeServer _server;
  final Map<String, List<FakeChunk>> _chunks = {};

  /// SearchFilters JSON the fake "infers": applied and returned in inferred_filters while
  /// understand is not false.
  Map<String, Object?>? inferredFilters;

  /// Degraded JSON of every search and ask.
  List<Map<String, Object?>> degraded = [];

  /// File id → similar file ids, best first.
  final Map<String, List<String>> similarFiles = {};

  /// The IndexStatus JSON.
  Map<String, Object?> indexStatus = fakeIndexReady;

  /// The QueueStats JSON.
  Map<String, Object?> queueStats = {
    'kinds': <Object?>[],
    'parked': <Object?>[],
    'oldest_queued_seconds': 0,
  };

  /// The bodies of POST /v1/search.
  final List<Map<String, Object?>> searchRequests = [];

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

    route('POST', '/v1/search', _search);
    route('GET', '/v1/suggest', _suggest);
    route('GET', '/v1/files/{id}/similar', _similar);
    route('GET', '/v1/admin/index', (r, p, c) => FakeResponse.json(200, indexStatus), admin: true);
    route('POST', '/v1/admin/index/reindex', _reindex, admin: true);
    route('GET', '/v1/admin/queue', (r, p, c) => FakeResponse.json(200, queueStats), admin: true);
  }

  void setChunks(String fileId, List<FakeChunk> chunks) => _chunks[fileId] = List.of(chunks);

  /// The live files of the caller's space that match [query] and [filters], best first (by score,
  /// then name), each with its best matches.
  List<FakeHit> find(FakeCaller c, String query, Map<String, Object?> filters) {
    final wanted = _wordsOf(query);
    if (wanted.isEmpty) {
      return const [];
    }
    final hits = <FakeHit>[];
    for (final node in _files.liveFiles(spaceId: c.account.spaceId)) {
      if (!_passes(c, node, filters)) {
        continue;
      }
      final matches = [
        for (final candidate in _candidates(c, node))
          if (_score(wanted, candidate.text) case final score when score > 0)
            (match: candidate, score: score),
      ];
      if (matches.isEmpty) {
        continue;
      }
      matches.sort((a, b) {
        final byScore = b.score.compareTo(a.score);
        if (byScore != 0) {
          return byScore;
        }
        final byKind = _kindOrder.indexOf(a.match.kind).compareTo(_kindOrder.indexOf(b.match.kind));
        return byKind != 0 ? byKind : a.match.order.compareTo(b.match.order);
      });
      hits.add((node: node, score: matches.first.score, matches: matches.take(3).toList()));
    }
    hits.sort((a, b) {
      final byScore = b.score.compareTo(a.score);
      return byScore != 0 ? byScore : a.node.name.compareTo(b.node.name);
    });
    return hits;
  }

  /// The card (name, the analysis's title and summary, and the tags), each chunk and each note.
  List<FakeCandidate> _candidates(FakeCaller c, FakeNode node) {
    final file = _files.fileOf(node, c.account);
    var order = 0;
    return [
      for (final (i, chunk) in (_chunks[node.id] ?? const <FakeChunk>[]).indexed)
        FakeCandidate('${node.id}:c$i', chunk.kind, chunk.text, {
          'page': ?chunk.page,
          'start_ms': ?chunk.startMs,
          'end_ms': ?chunk.endMs,
        }, order++),
      for (final note in _server.notes.notesOf(node.id))
        FakeCandidate('note:${note.id}', 'note', note.text, {'note_id': note.id}, order++),
      FakeCandidate(
        '${node.id}:card',
        'card',
        [
          node.name,
          ?file.analysis?.title,
          ?file.analysis?.summary,
          for (final tag in file.tags) tag.name,
        ].join(' '),
        const {},
        order++,
      ),
    ];
  }

  /// media_kinds, categories, tags, folder_id (at any depth) and has_notes apply; the other
  /// filters are returned and ignored.
  bool _passes(FakeCaller c, FakeNode node, Map<String, Object?> filters) {
    final file = _files.fileOf(node, c.account);
    List<String>? list(String key) => (filters[key] as List<Object?>?)?.cast<String>();
    final kinds = list('media_kinds');
    if (kinds != null && !kinds.contains(file.mediaKind?.toString())) {
      return false;
    }
    final categories = list('categories');
    if (categories != null && !categories.contains(file.category)) {
      return false;
    }
    final tags = list('tags')?.map((t) => t.toLowerCase());
    if (tags != null && !tags.every(file.tags.map((t) => t.name.toLowerCase()).contains)) {
      return false;
    }
    final folder = filters['folder_id'];
    if (folder is String && !_files.isInside(node, folder)) {
      return false;
    }
    final hasNotes = filters['has_notes'];
    if (hasNotes is bool && hasNotes != ((file.notesCount ?? 0) > 0)) {
      return false;
    }
    return true;
  }

  FakeResponse _search(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final body = r.jsonObject();
    final query = body?['query'];
    if (body == null || query is! String) {
      return FakeResponse.badRequest();
    }
    searchRequests.add(body);
    final understand = body['understand'] != false;
    final inferred = understand ? inferredFilters : null;
    final applied = {...?inferred, ...?(body['filters'] as Map<String, Object?>?)};
    final hits = find(c, query, applied);
    final limit = (body['limit'] as int?) ?? 20;
    final from = int.tryParse(body['cursor'] as String? ?? '') ?? 0;
    final page = hits.skip(from).take(limit).toList();
    final next = from + page.length;
    return FakeResponse.json(200, {
      'hits': [for (final hit in page) _hitJson(c, hit)],
      'applied_filters': applied,
      'inferred_filters': inferred ?? const <String, Object?>{},
      'degraded': degraded,
      'timings_ms': {'total': 1},
      'next_cursor': next < hits.length ? '$next' : null,
    });
  }

  Map<String, Object?> _hitJson(FakeCaller c, FakeHit hit) => {
    'file': _files.fileOf(hit.node, c.account).toJson(),
    'score': hit.score,
    'matches': [
      for (final m in hit.matches)
        {
          'chunk_id': m.match.chunkId,
          'kind': m.match.kind,
          'text': m.match.text,
          'locator': m.match.locator,
          'score': m.score,
        },
    ],
  };

  FakeResponse _suggest(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final text = (r.uri.queryParameters['q'] ?? '').toLowerCase();
    final limit = (int.tryParse(r.uri.queryParameters['limit'] ?? '') ?? 8).clamp(1, 20);
    final found =
        _files
            .liveFiles(spaceId: c.account.spaceId)
            .where((n) => text.isNotEmpty && n.name.toLowerCase().contains(text))
            .toList()
          ..sort((a, b) {
            final first = (a.name.toLowerCase().startsWith(text) ? 0 : 1).compareTo(
              b.name.toLowerCase().startsWith(text) ? 0 : 1,
            );
            return first != 0 ? first : a.name.compareTo(b.name);
          });
    return FakeResponse.json(200, {
      'items': [for (final n in found.take(limit)) _files.fileOf(n, c.account).toJson()],
      'next_cursor': null,
    });
  }

  FakeResponse _similar(FakeRequest r, Map<String, String> p, FakeCaller c) {
    final node = _files.visibleTo(c, p['id']!);
    if (node == null || node.trashed || node.kind != 'file') {
      return FakeResponse.problem(404, 'file_not_found', detail: 'no such file');
    }
    final limit = (int.tryParse(r.uri.queryParameters['limit'] ?? '') ?? 10).clamp(1, 50);
    final similar = [
      for (final id in similarFiles[node.id] ?? const <String>[])
        if (_files.visibleTo(c, id) case final n? when !n.trashed && n.kind == 'file') n,
    ].take(limit).toList();
    return FakeResponse.json(200, {
      'hits': [
        for (final (i, n) in similar.indexed)
          {
            'file': _files.fileOf(n, c.account).toJson(),
            'score': (0.9 - 0.1 * i).clamp(0.1, 0.9),
            'matches': <Object?>[],
          },
      ],
      'applied_filters': const <String, Object?>{},
      'inferred_filters': const <String, Object?>{},
      'degraded': <Object?>[],
      'timings_ms': {'total': 1},
      'next_cursor': null,
    });
  }

  FakeResponse _reindex(FakeRequest r, Map<String, String> p, FakeCaller c) {
    if (indexStatus['state'] == 'reindexing') {
      return FakeResponse.problem(409, 'reindex_running', detail: 'a reindex is running');
    }
    indexStatus = {...indexStatus, 'state': 'reindexing'};
    final estimate = indexStatus['estimate'] as Map<String, Object?>?;
    _server.emit('index.progress', {
      'state': 'reindexing',
      'coverage': indexStatus['coverage'],
      'done': 0,
      'total': estimate?['points'] ?? 0,
    });
    return FakeResponse.json(202, indexStatus);
  }

  static Set<String> _wordsOf(String text) =>
      _words.allMatches(text.toLowerCase()).map((m) => m[0]!).toSet();

  static double _score(Set<String> wanted, String text) {
    final words = _wordsOf(text);
    return wanted.where(words.contains).length / wanted.length;
  }
}
