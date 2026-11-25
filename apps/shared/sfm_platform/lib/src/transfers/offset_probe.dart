// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:io';

/// Where a tus upload stands on the server.
sealed class TusOffset {
  const TusOffset();
}

final class TusOffsetKnown extends TusOffset {
  const TusOffsetKnown(this.offset);

  final int offset;

  @override
  bool operator ==(Object other) => other is TusOffsetKnown && other.offset == offset;

  @override
  int get hashCode => offset.hashCode;

  @override
  String toString() => 'TusOffsetKnown($offset)';
}

/// The server no longer knows the upload.
final class TusUploadGone extends TusOffset {
  const TusUploadGone();

  @override
  bool operator ==(Object other) => other is TusUploadGone;

  @override
  int get hashCode => (TusUploadGone).hashCode;

  @override
  String toString() => 'TusUploadGone()';
}

class TusProbeException implements Exception {
  const TusProbeException(this.message);

  final String message;

  @override
  String toString() => 'TusProbeException: $message';
}

/// Asks the tus server about an upload with its URL alone, which is the upload's credential: no
/// token, so that it works whatever happened to the session meanwhile.
class OffsetProbe {
  OffsetProbe({HttpClient Function()? client}) : _client = client ?? HttpClient.new;

  final HttpClient Function() _client;

  static const _connectTimeout = Duration(seconds: 15);
  static const _answerTimeout = Duration(seconds: 30);

  /// HEAD with Tus-Resumable: 1.0.0 and no Authorization. 200 or 204 with Upload-Offset → known;
  /// 404 or 410 → gone; any other answer, or no answer, → TusProbeException.
  Future<TusOffset> offset(Uri uploadUrl) async {
    final response = await _send('HEAD', uploadUrl, (_) {});
    switch (response.statusCode) {
      case 200 || 204:
        final offset = int.tryParse(response.headers.value('upload-offset') ?? '');
        if (offset == null) {
          throw TusProbeException('HEAD ${response.statusCode} without Upload-Offset');
        }
        return TusOffsetKnown(offset);
      case 404 || 410:
        return const TusUploadGone();
      case final status:
        throw TusProbeException('HEAD answered $status');
    }
  }

  /// Empty PATCH at Upload-Offset = size, to collect the result of an upload the server already
  /// finished. 204 → the Sfm-File-Id header (TusProbeException when missing); 404 or 410 → null;
  /// anything else → TusProbeException.
  Future<String?> finish(Uri uploadUrl, int size) async {
    final response = await _send('PATCH', uploadUrl, (request) {
      // No body: HttpClient sends Content-Length: 0.
      request
        ..headers.set('Upload-Offset', '$size')
        ..headers.contentType = ContentType('application', 'offset+octet-stream');
    });
    switch (response.statusCode) {
      case 204:
        final fileId = response.headers.value('sfm-file-id');
        if (fileId == null || fileId.isEmpty) {
          throw const TusProbeException('PATCH 204 without Sfm-File-Id');
        }
        return fileId;
      case 404 || 410:
        return null;
      case final status:
        throw TusProbeException('PATCH answered $status');
    }
  }

  Future<HttpClientResponse> _send(
    String method,
    Uri url,
    void Function(HttpClientRequest request) prepare,
  ) async {
    final client = _client()..connectionTimeout = _connectTimeout;
    try {
      final request = await client.openUrl(method, url).timeout(_answerTimeout);
      request.headers.set('Tus-Resumable', '1.0.0');
      prepare(request);
      final response = await request.close().timeout(_answerTimeout);
      await response.drain<void>().timeout(_answerTimeout);
      return response;
    } on IOException catch (e) {
      // SocketException, HttpException and TlsException (a captive portal, a certificate the
      // device does not trust): the server did not answer.
      throw TusProbeException('$method: $e');
    } on TimeoutException {
      throw TusProbeException('$method: no answer within ${_answerTimeout.inSeconds} s');
    } finally {
      client.close(force: true);
    }
  }
}
