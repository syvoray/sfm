// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:convert';

import 'package:dio/dio.dart';

import '../api.dart';
import '../errors.dart';
import '../generated/generated.dart';
import '../sse_decoder.dart';

/// What the stream of POST /v1/ask brings.
sealed class AskEvent {
  const AskEvent();
}

final class AskSources extends AskEvent {
  const AskSources(this.sources);
  final List<ApiAskSource> sources;
}

final class AskDelta extends AskEvent {
  const AskDelta(this.text);
  final String text;
}

final class AskDone extends AskEvent {
  const AskDone(this.done);
  final ApiAskDoneEvent done;
}

/// The error event: the problem the server sent after the stream started.
final class AskError extends AskEvent {
  const AskError(this.problem);
  final SfmApiException problem;
}

/// Ask, answered from the files with citations (P07, contract §4.12).
class AskEndpoints {
  AskEndpoints(this._api);

  static const Duration defaultIdleTimeout = Duration(seconds: 60);

  final SfmApi _api;

  /// POST /v1/ask with Accept: text/event-stream. Completes when the stream starts (the server
  /// sends the status with the sources), or throws SfmApiException for a problem before it (with
  /// the problem's code). The stream yields AskSources, zero or more AskDelta, then AskDone or
  /// AskError, and closes. It ends with an SfmApiException error when the connection drops
  /// (network), after idleTimeout without a byte (timeout), when it closes before done or error
  /// (protocol, code stream_ended), and when cancel is cancelled (cancelled).
  Future<Stream<AskEvent>> ask(
    ApiAskRequest request, {
    CancelToken? cancel,
    Duration idleTimeout = defaultIdleTimeout,
  }) async {
    // Dio closes a response's body only through its token (cancelling the subscription to the
    // body does not reach the connection): the stream cancels this one when it finishes, which
    // closes the connection and makes the server stop the model (P07).
    final connection = CancelToken();
    unawaited(cancel?.whenCancel.then((_) => connection.cancel()));
    final Response<ResponseBody> response;
    try {
      response = await _api.authed.post<ResponseBody>(
        '/v1/ask',
        data: request.toJson(),
        cancelToken: connection,
        options: Options(
          responseType: ResponseType.stream,
          headers: {'accept': 'text/event-stream'},
        ),
      );
    } on DioException catch (e) {
      throw await _problemBefore(e);
    }
    return _events(response, cancel: cancel, connection: connection, idleTimeout: idleTimeout);
  }

  Stream<AskEvent> _events(
    Response<ResponseBody> response, {
    required CancelToken? cancel,
    required CancelToken connection,
    required Duration idleTimeout,
  }) {
    final out = StreamController<AskEvent>();
    final decoder = SseDecoder();
    StreamSubscription<String>? body;
    Timer? idle;
    var finished = false;

    /// Closes the stream, with error when there is one, and the connection.
    void finish([SfmApiException? error]) {
      if (finished) {
        return;
      }
      finished = true;
      idle?.cancel();
      unawaited(body?.cancel());
      if (!connection.isCancelled) {
        connection.cancel();
      }
      if (error != null) {
        out.addError(error);
      }
      unawaited(out.close());
    }

    void wait() {
      idle?.cancel();
      idle = Timer(idleTimeout, () => finish(const SfmApiException(SfmErrorKind.timeout)));
    }

    Map<String, Object?> json(String data) => jsonDecode(data) as Map<String, Object?>;

    void handle(SseMessage m) {
      switch (m.event) {
        case 'sources':
          out.add(AskSources(ApiAskSourcesEvent.fromJson(json(m.data)).sources));
        case 'delta':
          out.add(AskDelta(ApiAskDeltaEvent.fromJson(json(m.data)).text));
        case 'done':
          out.add(AskDone(ApiAskDoneEvent.fromJson(json(m.data))));
          finish();
        case 'error':
          out.add(AskError(_problemAfter(response, json(m.data))));
          finish();
      }
    }

    body = utf8.decoder
        .bind(response.data!.stream)
        .listen(
          (text) {
            wait();
            for (final m in decoder.add(text)) {
              if (finished) {
                return;
              }
              try {
                handle(m);
              } on Object catch (e) {
                finish(SfmApiException(SfmErrorKind.protocol, code: 'unexpected', detail: '$e'));
              }
            }
          },
          onError: (Object e) => finish(SfmApiException.from(e)),
          onDone: () => finish(const SfmApiException(SfmErrorKind.protocol, code: 'stream_ended')),
        );
    wait();
    unawaited(
      cancel?.whenCancel.then((_) => finish(const SfmApiException(SfmErrorKind.cancelled))),
    );
    out.onCancel = finish; // the listener left: stop reading
    return out.stream;
  }

  /// A problem response before the stream: Dio hands its body as a stream, which is read whole
  /// so that the problem's code maps as everywhere else.
  Future<SfmApiException> _problemBefore(DioException e) async {
    final response = e.response;
    final data = response?.data;
    if (response == null || data is! ResponseBody) {
      return SfmApiException.from(e);
    }
    final bytes = <int>[];
    try {
      await for (final chunk in data.stream) {
        bytes.addAll(chunk);
      }
    } on Object {
      // A body cut short: the status still says what happened.
    }
    return SfmApiException.from(
      DioException.badResponse(
        statusCode: response.statusCode ?? 0,
        requestOptions: e.requestOptions,
        response: Response<Object?>(
          requestOptions: e.requestOptions,
          statusCode: response.statusCode,
          headers: response.headers,
          data: bytes,
        ),
      ),
    );
  }

  /// The problem of an error event, mapped by its status as a problem response would be.
  SfmApiException _problemAfter(Response<ResponseBody> response, Map<String, Object?> problem) {
    final status = problem['status'] is int ? problem['status']! as int : 500;
    return SfmApiException.from(
      DioException.badResponse(
        statusCode: status,
        requestOptions: response.requestOptions,
        response: Response<Object?>(
          requestOptions: response.requestOptions,
          statusCode: status,
          data: problem,
        ),
      ),
    );
  }
}
