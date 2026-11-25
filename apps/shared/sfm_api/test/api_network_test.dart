// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Connections that go wrong under the client, over real sockets on the loopback.

import 'dart:convert';
import 'dart:io';

import 'package:sfm_api/sfm_api.dart';
import 'package:test/test.dart';

/// A server that answers each request's head with [onRequest].
Future<ServerSocket> _server(void Function(Socket socket) onRequest) async {
  final server = await ServerSocket.bind(InternetAddress.loopbackIPv4, 0);
  final sockets = <Socket>[];
  addTearDown(() async {
    for (final s in sockets) {
      s.destroy();
    }
    await server.close();
  });
  server.listen((socket) {
    sockets.add(socket);
    var seen = '';
    socket.listen((data) {
      seen += latin1.decode(data);
      if (seen.contains('\r\n\r\n')) {
        seen = '';
        onRequest(socket);
      }
    }, onError: (Object _) {});
  });
  return server;
}

/// A 200 that announces 1000 bytes and sends 100 of them.
void _startBody(Socket socket) => socket
  ..add(
    latin1.encode(
      'HTTP/1.1 200 OK\r\ncontent-type: application/octet-stream\r\ncontent-length: 1000\r\n\r\n',
    ),
  )
  ..add(List<int>.filled(100, 7));

Future<String> _target() async {
  final dir = await Directory.systemTemp.createTemp('sfm-network');
  addTearDown(() => dir.delete(recursive: true));
  return '${dir.path}/a.bin';
}

SfmApi _api(int port, {String scheme = 'http', Duration? receiveTimeout}) {
  final api = SfmApi(
    baseUrl: Uri.parse('$scheme://127.0.0.1:$port'),
    tokens: MemoryTokenStore(),
    receiveTimeout: receiveTimeout ?? const Duration(seconds: 60),
  );
  addTearDown(api.close);
  return api;
}

void main() {
  test('a download cut mid-body is network trouble, and its part stays', () async {
    final server = await _server((socket) {
      _startBody(socket);
      socket.flush().then((_) => socket.destroy());
    });
    final api = _api(server.port);
    final target = await _target();
    await expectLater(
      api.files.downloadTo(api.resolve('/v1/files/x/content?t=y'), target),
      throwsA(isA<SfmApiException>().having((e) => e.kind, 'kind', SfmErrorKind.network)),
    );
    expect(File(target).lengthSync(), 100);
  });

  test('a TLS handshake that is cut is network trouble, not a protocol error', () async {
    final server = await ServerSocket.bind(InternetAddress.loopbackIPv4, 0);
    addTearDown(server.close);
    server.listen((socket) => socket.destroy());
    final api = _api(server.port, scheme: 'https');
    await expectLater(
      api.serverInfo(),
      throwsA(
        // A HandshakeException or a reset socket, by the timing of the drop.
        isA<SfmApiException>()
            .having((e) => e.kind, 'kind', SfmErrorKind.network)
            .having((e) => e.isTransient, 'transient', isTrue),
      ),
    );
  });

  test('a server gone silent mid-download times out instead of hanging', () async {
    final server = await _server(_startBody); // then nothing, with the connection open
    final api = _api(server.port, receiveTimeout: const Duration(milliseconds: 200));
    await expectLater(
      api.files
          .downloadTo(api.resolve('/v1/files/x/content?t=y'), await _target())
          .timeout(const Duration(seconds: 5)),
      throwsA(isA<SfmApiException>().having((e) => e.kind, 'kind', SfmErrorKind.timeout)),
    );
  });
}
