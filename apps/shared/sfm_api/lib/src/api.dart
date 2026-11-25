// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:dio/dio.dart';

import 'endpoints/admin_endpoints.dart';
import 'endpoints/ai_endpoints.dart';
import 'endpoints/ask_endpoints.dart';
import 'endpoints/auth_endpoints.dart';
import 'endpoints/files_endpoints.dart';
import 'endpoints/nodes_endpoints.dart';
import 'endpoints/notes_endpoints.dart';
import 'endpoints/search_endpoints.dart';
import 'endpoints/tags_endpoints.dart';
import 'errors.dart';
import 'event_stream.dart';
import 'generated/generated.dart';
import 'token_refresh.dart';
import 'tokens.dart';
import 'tus_uploader.dart';

/// The SFM API of one server: typed endpoint groups over the generated client, with the tokens of
/// a TokenStore renewed on the way.
class SfmApi {
  SfmApi({
    required this.baseUrl,
    required TokenStore tokens,
    HttpClientAdapter? adapter,
    DateTime Function()? now,
    Duration refreshSkew = const Duration(seconds: 30),
    Duration connectTimeout = const Duration(seconds: 15),
    Duration receiveTimeout = const Duration(seconds: 60),
  }) : _tokens = tokens,
       _now = now ?? DateTime.now {
    _plain = _dio(baseUrl, adapter, connectTimeout, receiveTimeout);
    _authed = _dio(baseUrl, adapter, connectTimeout, receiveTimeout);
    // First, so that it sees each answer before the renewal of tokens handles it.
    final answered = InterceptorsWrapper(
      onResponse: (response, handler) {
        _answer();
        handler.next(response);
      },
      onError: (error, handler) {
        if (error.response != null) {
          _answer();
        }
        handler.next(error);
      },
    );
    _plain.interceptors.add(answered);
    _authed.interceptors.add(answered);
    final refresher = TokenRefresher(
      plain: _plain,
      store: tokens,
      now: _now,
      ended: _sessionEnded.add,
    );
    _authed.interceptors.add(
      AuthInterceptor(
        store: tokens,
        refresher: refresher,
        plain: _plain,
        now: _now,
        skew: refreshSkew,
      ),
    );
    auth = AuthEndpoints(this);
    admin = AdminEndpoints(this);
    ai = AiEndpoints(this);
    nodes = NodesEndpoints(this);
    files = FilesEndpoints(this);
    notes = NotesEndpoints(this);
    search = SearchEndpoints(this);
    ask = AskEndpoints(this);
    tags = TagsEndpoints(this);
    uploads = TusUploader(this);
  }

  final Uri baseUrl;
  final TokenStore _tokens;
  final DateTime Function() _now;
  final StreamController<SessionEndReason> _sessionEnded = StreamController.broadcast();
  final StreamController<void> _answered = StreamController.broadcast();
  late final Dio _plain; // no tokens: refresh, probe, signed URLs, tus
  late final Dio _authed; // the tokens of the store, renewed

  late final AuthEndpoints auth;
  late final AdminEndpoints admin;
  late final AiEndpoints ai;
  late final NodesEndpoints nodes;
  late final FilesEndpoints files;
  late final NotesEndpoints notes;
  late final SearchEndpoints search;
  late final AskEndpoints ask;
  late final TagsEndpoints tags;
  late final TusUploader uploads;

  /// The sessions that ended for good: a refused renewal, or a sign-out.
  Stream<SessionEndReason> get sessionEnded => _sessionEnded.stream;

  /// An event each time the server answers a call, whatever the status: it can be reached. An
  /// offline session takes it as the sign to ask the server again at once.
  Stream<void> get answered => _answered.stream;

  void _answer() {
    if (!_answered.isClosed) {
      _answered.add(null);
    }
  }

  /// The authenticated Dio, for the endpoint groups.
  Dio get authed => _authed;

  /// The Dio without tokens, for the public routes and signed URLs.
  Dio get plain => _plain;

  /// The store of this server's tokens.
  TokenStore get tokens => _tokens;

  /// The clock the tokens are measured with.
  DateTime now() => _now();

  /// Reports that the session ended (for sign-out).
  void reportEnded(SessionEndReason reason) => _sessionEnded.add(reason);

  /// The reference resolved against the server's address: content_url and tus Locations are
  /// relative.
  Uri resolve(String reference) => baseUrl.resolve(reference);

  /// A stream of GET /v1/events that reconnects after backoff[min(attempt, last)] when it drops
  /// or stays silent for idleTimeout; call start() on it.
  EventStream events({
    List<Duration> backoff = const [
      Duration(seconds: 1),
      Duration(seconds: 2),
      Duration(seconds: 4),
      Duration(seconds: 8),
      Duration(seconds: 16),
      Duration(seconds: 30),
    ],
    Duration idleTimeout = const Duration(seconds: 60),
  }) => EventStream(this, backoff: backoff, idleTimeout: idleTimeout);

  Future<ApiServerInfo> serverInfo() =>
      call(() => SystemApi(_plain).getServerInfo(extra: {'sfm.auth': false}));

  /// GET /v1/server-info with no tokens; SfmApiException(protocol, code: 'not_sfm') when the answer
  /// is not an SFM server-info.
  static Future<ApiServerInfo> probe(
    Uri baseUrl, {
    HttpClientAdapter? adapter,
    Duration timeout = const Duration(seconds: 10),
  }) async {
    final dio = _dio(baseUrl, adapter, timeout)..options.receiveTimeout = timeout;
    try {
      final response = await dio.get<Object?>('/v1/server-info');
      final data = response.data;
      if (data is! Map<String, dynamic>) {
        throw const SfmApiException(SfmErrorKind.protocol, code: 'not_sfm');
      }
      try {
        return ApiServerInfo.fromJson(data);
      } on Object {
        throw const SfmApiException(SfmErrorKind.protocol, code: 'not_sfm');
      }
    } on DioException catch (e) {
      throw SfmApiException.from(e);
    } finally {
      dio.close();
    }
  }

  /// The data of a call, its DioException as an SfmApiException.
  Future<T> call<T>(Future<Response<T>> Function() request) async {
    try {
      final response = await request();
      return response.data as T;
    } on DioException catch (e) {
      throw SfmApiException.from(e);
    }
  }

  void close() {
    unawaited(_sessionEnded.close());
    unawaited(_answered.close());
    _plain.close();
    _authed.close();
  }

  /// receiveTimeout bounds the wait for a response and between two of its chunks, so a server
  /// gone silent (power cut, a NAT that dropped the connection) fails a call, a renewal or a
  /// download instead of holding it forever; the event stream turns it off (it has its own idle
  /// timeout).
  static Dio _dio(
    Uri baseUrl,
    HttpClientAdapter? adapter,
    Duration connectTimeout, [
    Duration? receiveTimeout,
  ]) {
    final dio = Dio(
      BaseOptions(
        baseUrl: baseUrl.toString(),
        connectTimeout: connectTimeout,
        receiveTimeout: receiveTimeout,
        responseType: ResponseType.json,
      ),
    );
    if (adapter != null) {
      dio.httpClientAdapter = adapter;
    }
    return dio;
  }
}
