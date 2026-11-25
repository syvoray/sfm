// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:convert';
import 'dart:io';

import 'package:dio/dio.dart';

/// What went wrong with a call to the API.
enum SfmErrorKind {
  network,
  timeout,
  cancelled,
  unauthenticated,
  forbidden,
  notFound,
  conflict,
  invalid,
  tooLarge,
  rateLimited,
  unavailable,
  server,
  protocol,
}

/// A failed call to the API: what kind of failure, and the problem the server answered, if any.
class SfmApiException implements Exception {
  const SfmApiException(
    this.kind, {
    this.status,
    this.code,
    this.detail,
    this.requestId,
    this.retryAfter,
  });

  /// The exception for any error of a call: a DioException (a response, or a transport
  /// failure), an SfmApiException as it is, anything else as a protocol error.
  factory SfmApiException.from(Object error) {
    if (error is SfmApiException) {
      return error;
    }
    if (error is DioException) {
      final inner = error.error;
      if (inner is SfmApiException) {
        return inner;
      }
      final response = error.response;
      if (response != null && error.type == DioExceptionType.badResponse) {
        return _fromResponse(response);
      }
      return switch (error.type) {
        DioExceptionType.connectionTimeout ||
        DioExceptionType.sendTimeout ||
        DioExceptionType.receiveTimeout => const SfmApiException(SfmErrorKind.timeout),
        DioExceptionType.cancel => const SfmApiException(SfmErrorKind.cancelled),
        DioExceptionType.badCertificate => const SfmApiException(
          SfmErrorKind.network,
          code: 'bad_certificate',
        ),
        DioExceptionType.connectionError => const SfmApiException(SfmErrorKind.network),
        // A handshake cut on a flaky network, or a captive portal's certificate: the server is
        // out of reach, so lists fall back to the cache and transfers try again.
        _ when inner is TlsException => const SfmApiException(SfmErrorKind.network, code: 'tls'),
        _ when inner is SocketException || inner is HttpException => const SfmApiException(
          SfmErrorKind.network,
        ),
        _ => SfmApiException(
          SfmErrorKind.protocol,
          code: 'unexpected',
          detail: '${inner ?? error.message}',
        ),
      };
    }
    if (error is TlsException) {
      return const SfmApiException(SfmErrorKind.network, code: 'tls');
    }
    if (error is SocketException || error is HttpException) {
      return const SfmApiException(SfmErrorKind.network);
    }
    return SfmApiException(SfmErrorKind.protocol, code: 'unexpected', detail: '$error');
  }

  final SfmErrorKind kind;
  final int? status;
  final String? code; // the problem's code, e.g. name_conflict
  final String? detail;
  final String? requestId;
  final Duration? retryAfter; // from Retry-After on 429 and 503

  /// Network trouble or a failure on the server's side: worth retrying, never a reason to sign out.
  bool get isTransient => switch (kind) {
    SfmErrorKind.network ||
    SfmErrorKind.timeout ||
    SfmErrorKind.rateLimited ||
    SfmErrorKind.unavailable ||
    SfmErrorKind.server => true,
    _ => false,
  };

  @override
  String toString() =>
      'SfmApiException(${kind.name}'
      '${status == null ? '' : ', $status'}${code == null ? '' : ', $code'}'
      '${detail == null ? '' : ': $detail'})';
}

SfmApiException _fromResponse(Response<Object?> response) {
  final status = response.statusCode ?? 0;
  final problem = _problemOf(response.data);
  String? text(String key) => problem?[key] is String ? problem![key] as String : null;
  final kind = switch (status) {
    400 || 422 => SfmErrorKind.invalid,
    401 => SfmErrorKind.unauthenticated,
    403 => SfmErrorKind.forbidden,
    404 => SfmErrorKind.notFound,
    409 => SfmErrorKind.conflict,
    413 => SfmErrorKind.tooLarge,
    429 => SfmErrorKind.rateLimited,
    502 || 503 || 504 => SfmErrorKind.unavailable,
    >= 500 && < 600 => SfmErrorKind.server,
    _ => SfmErrorKind.protocol,
  };
  return SfmApiException(
    kind,
    status: status,
    code: text('code') ?? (status == 413 ? 'upload_too_large' : null),
    detail: text('detail'),
    requestId: text('request_id') ?? response.headers.value('x-request-id'),
    retryAfter: status == 429 || status == 503
        ? _retryAfter(response.headers.value('retry-after'))
        : null,
  );
}

/// The problem object of an error body: decoded already, or still bytes or text when the call
/// asked for bytes, a stream or plain text. Null when the body is not a JSON object.
Map<Object?, Object?>? _problemOf(Object? data) {
  try {
    final json = switch (data) {
      String() => jsonDecode(data),
      List<int>() => jsonDecode(utf8.decode(data)),
      _ => data,
    };
    return json is Map ? json : null;
  } on FormatException {
    return null;
  }
}

/// Retry-After in seconds or as an HTTP date; null when absent or unreadable.
Duration? _retryAfter(String? value) {
  if (value == null) {
    return null;
  }
  final seconds = int.tryParse(value.trim());
  if (seconds != null) {
    return Duration(seconds: seconds < 0 ? 0 : seconds);
  }
  try {
    final wait = HttpDate.parse(value).difference(DateTime.now());
    return wait.isNegative ? Duration.zero : wait;
  } on HttpException {
    return null;
  }
}
