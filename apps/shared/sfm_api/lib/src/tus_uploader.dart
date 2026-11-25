// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:convert';
import 'dart:io';
import 'dart:math';

import 'package:dio/dio.dart';

import 'api.dart';
import 'errors.dart';

/// A resumable upload, as the server last reported it.
class TusUpload {
  const TusUpload({
    required this.url,
    required this.length,
    required this.offset,
    this.fileId,
    this.versionId,
  });

  final Uri url; // absolute; holds the upload's secret
  final int length;
  final int offset; // bytes the server has
  final String? fileId; // Sfm-File-Id once the upload became a file
  final String? versionId; // Sfm-Version-Id

  bool get finished => fileId != null;
}

/// Sends files with tus 1.0 (P02A, Task 15). The creation carries the bearer token; the upload
/// URL is the credential of everything after it.
class TusUploader {
  TusUploader(this._api);

  static const int defaultChunkSize = 16 * 1024 * 1024;

  /// Offset mismatches in a row that send() resolves before it gives up.
  static const _maxMismatches = 3;

  final SfmApi _api;

  /// POST /v1/uploads with the bearer token. A zero-length upload comes back finished.
  Future<TusUpload> create({
    required String name,
    required int length,
    String? parentId,
    String? spaceId,
    DateTime? clientMTime,
    String onConflict = 'version',
    String? contentType,
  }) async {
    final metadata = {
      'name': name,
      'parent_id': ?parentId,
      'space_id': ?spaceId,
      'client_mtime': ?clientMTime?.toUtc().toIso8601String(),
      'on_conflict': onConflict,
      'content_type': ?contentType,
    };
    final response = await _send(
      () => _api.authed.post<String>(
        '/v1/uploads',
        options: _options({
          'upload-length': '$length',
          'upload-metadata': [
            for (final MapEntry(:key, :value) in metadata.entries)
              '$key ${base64.encode(utf8.encode(value))}',
          ].join(','),
        }),
      ),
    );
    final location = response.headers.value('location');
    if (location == null) {
      throw const SfmApiException(SfmErrorKind.protocol, code: 'no_upload_location');
    }
    return _upload(_api.resolve(location), response.headers, length: length, offset: 0);
  }

  /// HEAD on the upload URL, without Authorization. SfmApiException(notFound, code:
  /// 'upload_not_found') once it expired.
  Future<TusUpload> status(Uri url) async {
    final Response<String> response;
    try {
      response = await _send(() => _api.plain.headUri<String>(url, options: _options({})));
    } on SfmApiException catch (e) {
      if (e.status == 404) {
        // The answer to HEAD has no body to carry the code.
        throw SfmApiException(
          SfmErrorKind.notFound,
          status: 404,
          code: e.code ?? 'upload_not_found',
          requestId: e.requestId,
        );
      }
      rethrow;
    }
    final length = int.tryParse(response.headers.value('upload-length') ?? '');
    final offset = int.tryParse(response.headers.value('upload-offset') ?? '');
    if (length == null || offset == null) {
      throw const SfmApiException(SfmErrorKind.protocol, code: 'no_upload_offset');
    }
    return _upload(url, response.headers, length: length, offset: offset);
  }

  /// PATCHes the file from upload.offset to the end, chunkSize bytes per request, without
  /// Authorization. A 409 offset mismatch is resolved with status() and continues; a lost
  /// connection throws. onProgress gets the offset the server reports after each PATCH.
  Future<TusUpload> send(
    TusUpload upload,
    String localPath, {
    int chunkSize = defaultChunkSize,
    void Function(int sent, int total)? onProgress,
    CancelToken? cancel,
  }) async {
    RangeError.checkValueInInterval(chunkSize, 1, 1 << 40, 'chunkSize');
    final file = File(localPath);
    var current = upload;
    var mismatches = 0;
    while (!current.finished) {
      final start = current.offset;
      final n = min(chunkSize, current.length - start);
      final Response<String> response;
      try {
        response = await _api.plain.patchUri<String>(
          current.url,
          data: file.openRead(start, start + n),
          cancelToken: cancel,
          options: _options({
            'upload-offset': '$start',
            'content-type': 'application/offset+octet-stream',
            'content-length': '$n',
          }),
        );
      } on DioException catch (e) {
        if (_mismatchedOffset(e) && ++mismatches <= _maxMismatches) {
          current = await status(current.url);
          continue;
        }
        throw SfmApiException.from(e);
      }
      mismatches = 0;
      final offset = int.tryParse(response.headers.value('upload-offset') ?? '');
      if (offset == null || offset < start + n) {
        throw SfmApiException(
          SfmErrorKind.protocol,
          code: 'unexpected_offset',
          detail: 'sent bytes up to ${start + n}, the server has ${offset ?? 'none'}',
        );
      }
      current = _upload(current.url, response.headers, length: current.length, offset: offset);
      onProgress?.call(offset, current.length);
      if (n == 0 && !current.finished) {
        // Every byte is there and it is still no file: HEAD finishes it on the server.
        current = await status(current.url);
        if (!current.finished) {
          throw const SfmApiException(SfmErrorKind.protocol, code: 'upload_not_finished');
        }
      }
    }
    return current;
  }

  /// DELETE on the upload URL (an unfinished upload frees its space on the server). An upload
  /// that is gone already needs nothing.
  Future<void> abandon(Uri url) async {
    try {
      await _send(() => _api.plain.deleteUri<String>(url, options: _options({})));
    } on SfmApiException catch (e) {
      if (e.status != 404) {
        rethrow;
      }
    }
  }

  TusUpload _upload(Uri url, Headers headers, {required int length, required int offset}) =>
      TusUpload(
        url: url,
        length: length,
        offset: offset,
        fileId: headers.value('sfm-file-id'),
        versionId: headers.value('sfm-version-id'),
      );

  /// tus requests: Tus-Resumable on each, bodies read as text (tusd's own errors are text).
  Options _options(Map<String, String> headers) =>
      Options(headers: {'tus-resumable': '1.0.0', ...headers}, responseType: ResponseType.plain);

  Future<Response<String>> _send(Future<Response<String>> Function() request) async {
    try {
      return await request();
    } on DioException catch (e) {
      throw SfmApiException.from(e);
    }
  }
}

/// Whether the server refused a PATCH for its Upload-Offset (tusd's 409 ERR_MISMATCHED_OFFSET).
bool _mismatchedOffset(DioException e) {
  final data = e.response?.data;
  return e.response?.statusCode == 409 && data is String && data.contains('ERR_MISMATCHED_OFFSET');
}
