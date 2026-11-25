// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:convert';
import 'dart:io';

import 'package:dio/dio.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:test/test.dart';

DioException withResponse(
  int status, {
  Object? data,
  Map<String, List<String>> headers = const {},
}) {
  final options = RequestOptions(path: '/v1/x');
  return DioException(
    requestOptions: options,
    type: DioExceptionType.badResponse,
    response: Response(
      requestOptions: options,
      statusCode: status,
      data: data,
      headers: Headers.fromMap(headers),
    ),
  );
}

void main() {
  test('statuses map to kinds and problem bodies to codes', () {
    final problem = {
      'type': 'about:blank',
      'title': 'Conflict',
      'status': 409,
      'code': 'name_conflict',
      'detail': 'taken',
      'request_id': 'r1',
    };
    final conflict = SfmApiException.from(withResponse(409, data: problem));
    expect(
      (conflict.kind, conflict.code, conflict.detail, conflict.requestId),
      (SfmErrorKind.conflict, 'name_conflict', 'taken', 'r1'),
    );
    expect(SfmApiException.from(withResponse(422)).kind, SfmErrorKind.invalid);
    expect(SfmApiException.from(withResponse(404)).kind, SfmErrorKind.notFound);
    expect(
      SfmApiException.from(withResponse(413, data: 'ERR_MAX_SIZE_EXCEEDED')).code,
      'upload_too_large',
    );
    expect(SfmApiException.from(withResponse(500)).kind, SfmErrorKind.server);
    expect(SfmApiException.from(withResponse(503)).isTransient, isTrue);
    expect(SfmApiException.from(withResponse(401)).isTransient, isFalse);
  });

  test('a problem body read as bytes or as text keeps its code', () {
    const body = '{"status":404,"code":"no_thumbnail","detail":"none yet"}';
    final bytes = SfmApiException.from(withResponse(404, data: utf8.encode(body)));
    expect(
      (bytes.kind, bytes.code, bytes.detail),
      (SfmErrorKind.notFound, 'no_thumbnail', 'none yet'),
    );
    expect(SfmApiException.from(withResponse(404, data: body)).code, 'no_thumbnail');
    expect(SfmApiException.from(withResponse(404, data: utf8.encode('[1]'))).code, isNull);
    expect(SfmApiException.from(withResponse(404, data: utf8.encode('<html>'))).code, isNull);
    expect(SfmApiException.from(withResponse(404, data: [0xFF, 0xFE])).code, isNull);
  });

  test('Retry-After becomes retryAfter on 429', () {
    final e = SfmApiException.from(
      withResponse(
        429,
        headers: {
          'retry-after': ['6'],
        },
      ),
    );
    expect((e.kind, e.retryAfter), (SfmErrorKind.rateLimited, const Duration(seconds: 6)));
  });

  test('transport failures are network, timeout or cancelled', () {
    DioException of(DioExceptionType type) => DioException(
      requestOptions: RequestOptions(path: '/'),
      type: type,
    );
    expect(SfmApiException.from(of(DioExceptionType.connectionError)).kind, SfmErrorKind.network);
    expect(SfmApiException.from(of(DioExceptionType.receiveTimeout)).kind, SfmErrorKind.timeout);
    expect(SfmApiException.from(of(DioExceptionType.cancel)).kind, SfmErrorKind.cancelled);
    final cert = SfmApiException.from(of(DioExceptionType.badCertificate));
    expect((cert.kind, cert.code), (SfmErrorKind.network, 'bad_certificate'));
  });

  test('a TLS failure is network trouble with the code tls, wrapped by dio or bare', () {
    final wrapped = SfmApiException.from(
      DioException(
        requestOptions: RequestOptions(path: '/'),
        error: const HandshakeException('Connection terminated during handshake'),
      ),
    );
    final bare = SfmApiException.from(const TlsException('handshake'));
    for (final e in [wrapped, bare]) {
      expect((e.kind, e.code, e.isTransient), (SfmErrorKind.network, 'tls', true));
    }
  });

  test('a body cut by the connection is network trouble, wrapped by dio or bare', () {
    const cut = HttpException('Connection closed while receiving data');
    final wrapped = SfmApiException.from(
      DioException(
        requestOptions: RequestOptions(path: '/'),
        error: cut,
      ),
    );
    for (final e in [wrapped, SfmApiException.from(cut)]) {
      expect((e.kind, e.isTransient), (SfmErrorKind.network, true));
    }
  });
}
