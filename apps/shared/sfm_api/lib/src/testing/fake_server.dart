// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:convert';
import 'dart:io';
import 'dart:math';
import 'dart:typed_data';

import 'package:dio/dio.dart';

import '../generated/generated.dart';
import 'fake_accounts.dart';
import 'fake_ai.dart';
import 'fake_ask.dart';
import 'fake_events.dart';
import 'fake_files.dart';
import 'fake_insights.dart';
import 'fake_notes.dart';
import 'fake_router.dart';
import 'fake_search.dart';
import 'fake_tus.dart';

/// What a fake route receives. Header names are lower case.
class FakeRequest {
  FakeRequest({required this.method, required this.uri, required this.headers, required this.body});

  final String method;
  final Uri uri;
  final Map<String, String> headers;
  final List<int> body;

  /// The value of a header, by a name in any case.
  String? header(String name) => headers[name.toLowerCase()];

  /// The decoded JSON body; null when the body is empty.
  Object? json() => body.isEmpty ? null : jsonDecode(utf8.decode(body));

  /// The body when it is a JSON object; null when it is empty, not JSON or not an object.
  Map<String, Object?>? jsonObject() {
    try {
      final value = json();
      return value is Map<String, Object?> ? value : null;
    } on FormatException {
      return null;
    }
  }
}

/// What a fake route answers. Header names are lower case.
class FakeResponse {
  FakeResponse(this.status, {Map<String, String> headers = const {}, Stream<List<int>>? body})
    : headers = {for (final e in headers.entries) e.key.toLowerCase(): e.value},
      body = body ?? const Stream.empty(),
      lost = false;

  /// No answer: the connection drops, as dispatch reports with null.
  FakeResponse.connectionLost()
    : status = 0,
      headers = {},
      body = const Stream.empty(),
      lost = true;

  factory FakeResponse.json(int status, Object? json, {Map<String, String> headers = const {}}) =>
      FakeResponse(
        status,
        headers: {'content-type': 'application/json', ...headers},
        body: Stream.value(utf8.encode(jsonEncode(json))),
      );

  /// application/problem+json with type, title, status, code, detail (when given) and request_id;
  /// the X-Request-Id header carries the same id.
  factory FakeResponse.problem(
    int status,
    String code, {
    String? detail,
    Map<String, String> headers = const {},
  }) {
    final id = _nextRequestId();
    return FakeResponse.json(
      status,
      {
        'type': 'about:blank',
        'title': _statusText(status),
        'status': status,
        'code': code,
        'detail': ?detail,
        'request_id': id,
      },
      headers: {'content-type': 'application/problem+json', 'x-request-id': id, ...headers},
    );
  }

  /// 400 bad_request: the body is missing or is not the JSON the route expects.
  factory FakeResponse.badRequest() =>
      FakeResponse.problem(400, 'bad_request', detail: 'the request body is not valid');

  factory FakeResponse.text(
    int status,
    String text, {
    String contentType = 'text/plain; charset=utf-8',
  }) => FakeResponse(
    status,
    headers: {'content-type': contentType},
    body: Stream.value(utf8.encode(text)),
  );

  factory FakeResponse.bytes(
    int status,
    List<int> bytes, {
    required String contentType,
    Map<String, String> headers = const {},
  }) => FakeResponse(
    status,
    headers: {'content-type': contentType, 'content-length': '${bytes.length}', ...headers},
    body: Stream.value(bytes),
  );

  final int status;
  final Map<String, String> headers;
  final Stream<List<int>> body;
  final bool lost;
}

int _requestIds = 0;

/// A random version 4 UUID.
String _randomUuid() {
  final random = Random();
  String hex(int digits) =>
      [for (var i = 0; i < digits; i++) random.nextInt(16).toRadixString(16)].join();
  final variant = (8 + random.nextInt(4)).toRadixString(16);
  return '${hex(8)}-${hex(4)}-4${hex(3)}-$variant${hex(3)}-${hex(12)}';
}

String _nextRequestId() => 'fake-${(++_requestIds).toString().padLeft(6, '0')}';

String _statusText(int status) => switch (status) {
  200 => 'OK',
  201 => 'Created',
  202 => 'Accepted',
  204 => 'No Content',
  400 => 'Bad Request',
  401 => 'Unauthorized',
  403 => 'Forbidden',
  404 => 'Not Found',
  405 => 'Method Not Allowed',
  409 => 'Conflict',
  410 => 'Gone',
  412 => 'Precondition Failed',
  413 => 'Request Entity Too Large',
  415 => 'Unsupported Media Type',
  422 => 'Unprocessable Entity',
  429 => 'Too Many Requests',
  500 => 'Internal Server Error',
  503 => 'Service Unavailable',
  _ => 'Error',
};

/// The signed-in account of a request and the session of its access token.
class FakeCaller {
  FakeCaller(this.account, this.sessionId);
  final FakeAccount account;
  final String sessionId;
}

/// A fake SFM server that speaks the API of the contract in memory (for dio) or on a socket. Its
/// clock moves only with [advance].
class SfmFakeServer {
  SfmFakeServer({DateTime? startAt}) : _now = startAt ?? DateTime.utc(2026, 11, 22, 12) {
    accounts = FakeAccounts(this)..register(router);
    events = FakeEvents(this)..register(router);
    files = FakeFiles(this)..register(router);
    tus = FakeTus(this)..register(router);
    ai = FakeAi(this)..register(router);
    insights = FakeInsights(this)..register(router);
    notes = FakeNotes(this)..register(router);
    search = FakeSearch(this)..register(router);
    asks = FakeAsk(this)..register(router);
    router.add('GET', '/v1/server-info', (_, _) => FakeResponse.json(200, _serverInfo().toJson()));
  }

  static const String defaultPassword = 'correct horse battery staple';

  // What GET /v1/server-info announces.
  List<String> features = ['files'];
  String minClientVersion = '0.1.0';
  int maxUploadBytes = 53687091200;

  /// The lifetime of an access token; the previous refresh generation is accepted for 60 s.
  Duration accessTtl = const Duration(minutes: 15);

  /// The identity of this fake instance (GET /v1/server-info): a new UUID for each fake server,
  /// so that two of them are two servers to a client.
  final String instanceId = _randomUuid();

  /// The routes; the parts of the fake (accounts, files, uploads, events) add theirs.
  final FakeRouter router = FakeRouter();

  /// The accounts, their sessions and tokens.
  late final FakeAccounts accounts;

  /// The event streams.
  late final FakeEvents events;

  /// The folders and files of every account's personal space.
  late final FakeFiles files;

  /// The tus uploads.
  late final FakeTus tus;

  /// The AI: its status, administration and usage (P04).
  late final FakeAi ai;

  /// What GET /v1/admin/ai/presets lists, as AiPreset JSON. Default: fakeAiPresets.
  List<Map<String, Object?>> get aiPresets => ai.presets;
  set aiPresets(List<Map<String, Object?>> value) => ai.presets = value;

  /// What POST .../discover lists, by preset id, as AiDiscoveredModel JSON without "registered"
  /// (the fake fills it). Default: fakeDiscoverable.
  Map<String, List<Map<String, Object?>>> get discoverable => ai.discoverable;
  set discoverable(Map<String, List<Map<String, Object?>>> value) => ai.discoverable = value;

  /// Calls the binding preview estimates for a role (units = calls * 1000 tokens, cost = calls *
  /// 0.002 USD); a role with calls needs confirm_estimate. Default: empty (no confirmation).
  Map<String, int> get pendingCalls => ai.pendingCalls;

  /// Model names whose capability tests fail with the error "fake probe failure".
  Set<String> get failingModels => ai.failingModels;

  /// Model names with a price for every unit: a budget in US dollars for a role whose model has
  /// none is refused with 422 price_unknown, at binding and when the budgets change (P04).
  Set<String> get pricedModels => ai.pricedModels;

  /// SFM_AI_EXTERNAL=deny: creating a connection to an external address answers 422
  /// external_denied.
  bool get externalDenied => ai.externalDenied;
  set externalDenied(bool value) => ai.externalDenied = value;

  /// One local connection "Local AI" (preset vllm, http://192.168.1.20:8000/v1) with the models
  /// fake-chat (chat, vision), fake-asr, fake-embed and fake-rerank, every role bound and tested;
  /// emits ai.status.
  void bindAllRolesLocally() => ai.bindAllRolesLocally();

  void setAiUsage({
    required List<Map<String, Object?>> items,
    List<Map<String, Object?>> budgets = const [],
  }) => ai.setUsage(items: items, budgets: budgets);

  /// The body GET /v1/ai/status answers now (the ai.status event carries the same).
  Map<String, Object?> aiStatusJson() => ai.aiStatusJson();

  /// The files' analysis, text and transcript, their reanalysis and the taxonomy (P05).
  late final FakeInsights insights;

  /// The Analysis JSON; also sets the file's category.
  void setAnalysis(String fileId, Map<String, Object?> analysis) =>
      insights.setAnalysis(fileId, analysis);

  void setExtractedText(
    String fileId,
    List<String> pages, {
    bool truncated = false,
    Set<int> needsVision = const {},
  }) => insights.setExtractedText(fileId, pages, truncated: truncated, needsVision: needsVision);

  void setTranscript(
    String fileId,
    List<(int startMs, int endMs, String text)> segments, {
    String language = 'pt',
  }) => insights.setTranscript(fileId, segments, language: language);

  /// `<fileId>:analysis` or `<fileId>:all`, in order.
  List<String> get reanalyzed => insights.reanalyzed;

  /// The input tokens POST /v1/admin/reanalyze estimates per file (2000).
  int get reanalyzeTokensPerFile => insights.reanalyzeTokensPerFile;
  set reanalyzeTokensPerFile(int value) => insights.reanalyzeTokensPerFile = value;

  /// Default: fakeTaxonomy, the 13 keys of spec §10 with English labels.
  List<Map<String, Object?>> get taxonomy => insights.taxonomy;
  set taxonomy(List<Map<String, Object?>> value) => insights.taxonomy = value;

  /// The notes of the files (P05).
  late final FakeNotes notes;

  /// True (default): a new voice note starts "pending"; false: "no_model".
  bool get asrBound => notes.asrBound;
  set asrBound(bool value) => notes.asrBound = value;

  /// 600000; also server-info's limits.note_max_duration_ms while features has "ingestion".
  int get maxNoteDurationMs => notes.maxNoteDurationMs;
  set maxNoteDurationMs(int value) => notes.maxNoteDurationMs = value;

  FakeNote? note(String id) => notes.note(id);

  /// Oldest first.
  List<FakeNote> notesOf(String fileId) => notes.notesOf(fileId);

  /// What the worker does when the transcription ends: text, transcript_status done, and a
  /// note.updated event.
  void finishTranscription(String noteId, String text, {String language = 'pt'}) =>
      notes.finishTranscription(noteId, text, language: language);

  void failTranscription(String noteId) => notes.failTranscription(noteId);

  /// Search, suggestions, similar files, the index and the queue (P06, P02 part B).
  late final FakeSearch search;

  void setChunks(String fileId, List<FakeChunk> chunks) => search.setChunks(fileId, chunks);

  /// SearchFilters JSON the fake "infers": applied and returned in inferred_filters while
  /// understand is not false.
  Map<String, Object?>? get inferredFilters => search.inferredFilters;
  set inferredFilters(Map<String, Object?>? value) => search.inferredFilters = value;

  /// Degraded JSON of every search and ask.
  List<Map<String, Object?>> get searchDegraded => search.degraded;
  set searchDegraded(List<Map<String, Object?>> value) => search.degraded = value;

  /// File id → similar file ids, best first.
  Map<String, List<String>> get similarFiles => search.similarFiles;

  /// The IndexStatus JSON; default fakeIndexReady.
  Map<String, Object?> get indexStatus => search.indexStatus;
  set indexStatus(Map<String, Object?> value) => search.indexStatus = value;

  /// The QueueStats JSON; default {"kinds": [], "parked": [], "oldest_queued_seconds": 0}.
  Map<String, Object?> get queueStats => search.queueStats;
  set queueStats(Map<String, Object?> value) => search.queueStats = value;

  /// The bodies of POST /v1/search.
  List<Map<String, Object?>> get searchRequests => search.searchRequests;

  /// Ask (P07).
  late final FakeAsk asks;

  /// The next POST /v1/ask; null answers from the fake search.
  FakeAskScript? get askScript => asks.script;
  set askScript(FakeAskScript? value) => asks.script = value;

  /// The bodies of POST /v1/ask.
  List<Map<String, Object?>> get askRequests => asks.requests;

  /// Ask responses whose body the client still reads (cancelling the subscription closes one).
  int get openAskStreams => asks.openStreams;

  DateTime _now;
  DateTime get now => _now;
  void advance(Duration by) => _now = _now.add(by);

  int _ids = 0;

  /// A new id, shaped as a UUID; ids follow one another.
  String newId() => '018f3b5e-7c1a-7000-9000-${(++_ids).toRadixString(16).padLeft(12, '0')}';

  FakeAccount seedAdmin({
    String email = 'admin@example.com',
    String name = 'Admin',
    String password = defaultPassword,
    String locale = 'en',
  }) => accounts.create(email: email, name: name, password: password, admin: true, locale: locale);

  FakeAccount seedUser({
    required String email,
    String name = 'User',
    String password = defaultPassword,
    bool admin = false,
  }) => accounts.create(email: email, name: name, password: password, admin: admin, locale: 'en');

  FakeAccount? accountByEmail(String email) => accounts.byEmail(email);

  /// Every access token issued so far is refused with invalid_token.
  void expireAccessTokens() => accounts.expireAccessTokens();

  /// Later requests of the account's sessions get session_ended.
  void revokeSessionsOf(FakeAccount account) => accounts.revokeSessionsOf(account);

  /// A folder in parentId, a live folder of owner's space; throws StateError when the name is
  /// taken.
  FakeNode seedFolder(FakeAccount owner, String parentId, String name) =>
      files.seedFolder(owner, parentId, name);

  /// A file, or a new version of the live sibling with the same name. mediaKind defaults from mime
  /// (image/*, audio/*, video/*; application/pdf and text/* are document; the rest other), as
  /// P02B's probe would set it. pipeline is the PipelineStatus JSON of the new version.
  FakeNode seedFile(
    FakeAccount owner,
    String parentId,
    String name,
    List<int> bytes, {
    String mime = 'text/plain',
    String? mediaKind,
    DateTime? clientMTime,
    Map<String, Object?>? pipeline,
  }) => files.seedFile(
    owner,
    parentId,
    name,
    bytes,
    mime: mime,
    mediaKind: mediaKind,
    clientMTime: clientMTime,
    pipeline: pipeline,
  );

  /// The live node at path ('/Docs/a.txt', names in any case) of owner's space; null when absent
  /// or trashed.
  FakeNode? nodeAt(FakeAccount owner, String path) => files.nodeAt(owner, path);

  /// The bytes of the file's current version.
  List<int>? contentOf(String fileId) => files.contentOf(fileId);

  int versionCountOf(String fileId) => files.versionCountOf(fileId);

  /// Applies names as the AI's tags, as the analysis does (P05): a name the user applied or
  /// rejected stays as it is, and an AI tag left out goes away.
  void setAiTags(String fileId, List<String> names) => files.setAiTags(fileId, names);

  /// The next PATCH stores this many bytes of its body and then the connection drops, the way
  /// tusd keeps what it received before a network failure.
  void failPatchAfter(int bytes) => tus.failPatchAfter(bytes);

  /// An event to every open stream, or to the streams of one account.
  void emit(String type, Map<String, Object?> data, {FakeAccount? to}) =>
      events.emit(type, data, to: to);

  /// A `: ping` comment on every open stream.
  void ping() => events.ping();

  /// Ends the open streams, as a proxy or a server restart would.
  void closeEventStreams() => events.closeAll();

  int get openEventStreams => events.openStreams;

  /// Runs handler with the caller of the request's bearer token, or answers the 401 (403 when
  /// admin is required and the caller is not an admin).
  FutureOr<FakeResponse> authorized(
    FakeRequest request,
    FutureOr<FakeResponse> Function(FakeCaller caller) handler, {
    bool admin = false,
  }) {
    final (caller, problem) = accounts.authenticate(request);
    if (caller == null) {
      return problem!;
    }
    if (admin && caller.account.role != 'admin') {
      return FakeResponse.problem(403, 'forbidden', detail: 'this action is reserved to admins');
    }
    return handler(caller);
  }

  // Faults.
  final List<({String method, String path, FakeResponse? response})> _faults = [];

  /// The next request of method on path (without query) gets response.
  void failNext(String method, String path, FakeResponse response) =>
      _faults.add((method: method.toUpperCase(), path: path, response: response));

  /// The next request of method on path fails as a lost connection.
  void dropNext(String method, String path) =>
      _faults.add((method: method.toUpperCase(), path: path, response: null));

  /// While true, every request fails as a lost connection.
  bool offline = false;

  // Inspection.
  final List<FakeRequest> _requests = [];
  List<FakeRequest> get requests => List.unmodifiable(_requests);

  /// The requests seen for that exact path (without query).
  int count(String method, String path) =>
      _requests.where((r) => r.method == method.toUpperCase() && r.uri.path == path).length;

  /// Answers one request, as both transports do; null means the connection is lost.
  Future<FakeResponse?> dispatch(FakeRequest request) async {
    _requests.add(request);
    if (offline) {
      return null;
    }
    final fault = _faults.indexWhere(
      (f) => f.method == request.method && f.path == request.uri.path,
    );
    if (fault >= 0) {
      return _faults.removeAt(fault).response;
    }
    final response = await router.handle(request);
    if (response.lost) {
      return null;
    }
    response.headers.putIfAbsent('x-request-id', _nextRequestId);
    // As net/http: the answer to HEAD has headers only.
    return request.method == 'HEAD'
        ? FakeResponse(response.status, headers: response.headers)
        : response;
  }

  /// A dio adapter that answers in memory. It resolves in microtasks only (no Timer), so widget
  /// tests can use it without runAsync.
  HttpClientAdapter adapter() => _FakeAdapter(this);

  HttpServer? _http;

  /// Binds 127.0.0.1 on a free port and answers there; returns `http://127.0.0.1:<port>`.
  Future<Uri> serve() async {
    var http = _http;
    if (http == null) {
      http = _http = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      http.listen(_serveOne);
    }
    return Uri.parse('http://127.0.0.1:${http.port}');
  }

  Future<void> _serveOne(HttpRequest request) async {
    final body = <int>[];
    await for (final chunk in request) {
      body.addAll(chunk);
    }
    final headers = <String, String>{};
    request.headers.forEach((name, values) => headers[name.toLowerCase()] = values.join(', '));
    final response = await dispatch(
      FakeRequest(method: request.method, uri: request.uri, headers: headers, body: body),
    );
    if (response == null) {
      final socket = await request.response.detachSocket(writeHeaders: false);
      socket.destroy();
      return;
    }
    request.response
      ..statusCode = response.status
      ..bufferOutput = false; // an event stream must not wait for a full buffer
    response.headers.forEach(request.response.headers.set);
    await request.response.addStream(response.body);
    await request.response.close();
  }

  Future<void> close() async {
    events.closeAll();
    await _http?.close(force: true);
    _http = null;
  }

  ApiServerInfo _serverInfo() => ApiServerInfo(
    name: 'Syvoray File Master',
    version: '0.1.0',
    commit: 'fake',
    apiVersion: ApiServerInfoApiVersionEnum.v1,
    instanceId: instanceId,
    minClientVersion: minClientVersion,
    features: List.of(features),
    limits: {
      'max_upload_bytes': maxUploadBytes,
      // P05 announces it with ingestion (contract §4.14).
      if (features.contains('ingestion')) 'note_max_duration_ms': maxNoteDurationMs,
    },
  );
}

class _FakeAdapter implements HttpClientAdapter {
  _FakeAdapter(this._server);
  final SfmFakeServer _server;

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    final body = <int>[];
    if (requestStream != null) {
      await for (final chunk in requestStream) {
        body.addAll(chunk);
      }
    }
    final headers = <String, String>{};
    options.headers.forEach((name, value) {
      if (value != null) {
        headers[name.toLowerCase()] = value is List ? value.join(', ') : '$value';
      }
    });
    final contentType = options.contentType;
    if (contentType != null) {
      headers.putIfAbsent('content-type', () => contentType);
    }
    final response = await _server.dispatch(
      FakeRequest(
        method: options.method.toUpperCase(),
        uri: options.uri,
        headers: headers,
        body: body,
      ),
    );
    if (response == null) {
      throw DioException.connectionError(
        requestOptions: options,
        reason: 'the fake server dropped the connection',
      );
    }
    return ResponseBody(
      response.body.map(Uint8List.fromList),
      response.status,
      headers: {
        for (final e in response.headers.entries) e.key: [e.value],
      },
    );
  }

  @override
  void close({bool force = false}) {}
}
