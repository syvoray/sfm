// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_platform/sfm_platform.dart';

void main() {
  late HttpServer server;
  late List<(String, HttpHeaders)> seen;
  late void Function(HttpResponse) answer;

  setUp(() async {
    server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
    seen = [];
    server.listen((request) async {
      await request.drain<void>();
      seen.add((request.method, request.headers));
      answer(request.response);
      await request.response.close();
    });
  });
  tearDown(() => server.close(force: true));

  Uri upload() => Uri.parse('http://127.0.0.1:${server.port}/v1/uploads/abc');

  test('offset reads Upload-Offset from a HEAD with the tus header and no Authorization', () async {
    answer = (r) => r
      ..statusCode = 200
      ..headers.set('Upload-Offset', '42')
      ..headers.set('Upload-Length', '100');
    expect(await OffsetProbe().offset(upload()), const TusOffsetKnown(42));
    final (method, headers) = seen.single;
    expect(method, 'HEAD');
    expect(headers.value('tus-resumable'), '1.0.0');
    expect(headers.value('authorization'), isNull);
  });

  test('offset reports a gone upload for 404 and 410', () async {
    for (final status in [404, 410]) {
      answer = (r) => r.statusCode = status;
      expect(await OffsetProbe().offset(upload()), const TusUploadGone(), reason: '$status');
    }
  });

  test('offset fails on a server error instead of guessing', () async {
    answer = (r) => r.statusCode = 500;
    await expectLater(OffsetProbe().offset(upload()), throwsA(isA<TusProbeException>()));
  });

  test('offset fails when the server is unreachable', () async {
    final dead = upload();
    await server.close(force: true);
    await expectLater(OffsetProbe().offset(dead), throwsA(isA<TusProbeException>()));
  });

  test('finish sends an empty PATCH at the size and returns Sfm-File-Id', () async {
    answer = (r) => r
      ..statusCode = 204
      ..headers.set('Sfm-File-Id', 'node-1');
    expect(await OffsetProbe().finish(upload(), 100), 'node-1');
    final (method, headers) = seen.single;
    expect(method, 'PATCH');
    expect(headers.value('upload-offset'), '100');
    expect(headers.value('content-length'), '0');
    expect(headers.contentType?.mimeType, 'application/offset+octet-stream');
    expect(headers.value('tus-resumable'), '1.0.0');
  });

  test('finish returns null when the upload is gone', () async {
    answer = (r) => r.statusCode = 404;
    expect(await OffsetProbe().finish(upload(), 100), isNull);
  });

  test('offset takes 204 too, and needs Upload-Offset', () async {
    answer = (r) => r
      ..statusCode = 204
      ..headers.set('Upload-Offset', '7');
    expect(await OffsetProbe().offset(upload()), const TusOffsetKnown(7));
    answer = (r) => r.statusCode = 200;
    await expectLater(OffsetProbe().offset(upload()), throwsA(isA<TusProbeException>()));
  });

  test('finish needs a file id, and a gone upload is null for 410 too', () async {
    answer = (r) => r
      ..statusCode = 204
      ..headers.set('Sfm-File-Id', '');
    await expectLater(OffsetProbe().finish(upload(), 100), throwsA(isA<TusProbeException>()));
    answer = (r) => r.statusCode = 410;
    expect(await OffsetProbe().finish(upload(), 100), isNull);
    answer = (r) => r.statusCode = 500;
    await expectLater(OffsetProbe().finish(upload(), 100), throwsA(isA<TusProbeException>()));
  });

  test('a TLS failure is a server that did not answer', () async {
    // A plain TCP server on an https URL: the handshake fails, as behind a captive portal or with
    // a certificate the device does not trust.
    final plain = await ServerSocket.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(plain.close);
    plain.listen((socket) {
      socket.write('HTTP/1.1 200 OK\r\nContent-Length: 0\r\n\r\n');
      unawaited(socket.flush().then((_) => socket.close()));
    });
    final tls = Uri.parse('https://127.0.0.1:${plain.port}/v1/uploads/abc');
    await expectLater(OffsetProbe().offset(tls), throwsA(isA<TusProbeException>()));
    await expectLater(OffsetProbe().finish(tls, 100), throwsA(isA<TusProbeException>()));
  });
}
