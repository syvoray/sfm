// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';
import 'dart:math';
import 'dart:typed_data';

import 'package:dio/dio.dart';

import '../api.dart';
import '../errors.dart';
import '../generated/generated.dart';

/// Files: listings across folders, versions, favorites, thumbnails and content.
class FilesEndpoints {
  FilesEndpoints(this._api);

  final SfmApi _api;

  FilesApi get _files => FilesApi(_api.authed);

  /// One page of live files across folders (every space of the user by default), filtered.
  Future<ApiFilePage> list({
    String? spaceId,
    ApiMediaKind? mediaKind,
    String? tag,
    bool? favorite,
    ApiFileSort sort = ApiFileSort.recent,
    String? cursor,
    int limit = 50,
  }) => _api.call(
    () => _files.listFiles(
      spaceId: spaceId,
      mediaKind: mediaKind,
      tag: tag,
      favorite: favorite,
      sort: sort,
      cursor: cursor,
      limit: limit,
    ),
  );

  /// A file with its current version, tags and a signed content URL.
  Future<ApiFile> file(String id) => _api.call(() => _files.getFile(id: id));

  /// The stored versions of a file, newest first: the one page the route returns (it takes no
  /// cursor).
  Future<List<ApiFileVersion>> versions(String id) async =>
      (await _api.call(() => _files.listFileVersions(id: id))).items;

  /// Makes an old version current again, as a new version.
  Future<ApiFile> restoreVersion(String fileId, String versionId) =>
      _api.call(() => _files.restoreFileVersion(id: fileId, versionId: versionId));

  Future<void> setFavorite(String fileId, bool favorite) {
    final tags = TagsApi(_api.authed);
    return _api.call(
      () => favorite ? tags.addFavorite(id: fileId) : tags.removeFavorite(id: fileId),
    );
  }

  /// The absolute signed URL of the file's content; download asks for Content-Disposition
  /// attachment.
  Uri contentUri(ApiFile file, {bool download = false}) {
    final url = _api.resolve(file.contentUrl);
    return download
        ? url.replace(queryParameters: {...url.queryParameters, 'download': 'true'})
        : url;
  }

  /// Thumbnail bytes with the bearer token, or null when the server has none (404 no_thumbnail).
  Future<Uint8List?> thumbnail(String nodeId, {int size = 256}) async {
    try {
      return await _api.call(() => _files.getFileThumbnail(id: nodeId, size: size));
    } on SfmApiException catch (e) {
      if (e.status == 404 && e.code == 'no_thumbnail') {
        return null;
      }
      rethrow;
    }
  }

  /// Bytes [start, start + length) of a signed content URL; fewer at the end of the file. The URL
  /// is the credential: no token is sent.
  Future<Uint8List> readRange(Uri contentUrl, {int start = 0, required int length}) async {
    RangeError.checkNotNegative(start, 'start');
    RangeError.checkNotNegative(length, 'length');
    if (length == 0) {
      return Uint8List(0);
    }
    final Response<List<int>> response;
    try {
      response = await _api.plain.getUri<List<int>>(
        contentUrl,
        options: Options(
          responseType: ResponseType.bytes,
          headers: {'range': 'bytes=$start-${start + length - 1}'},
          validateStatus: (status) => status == 200 || status == 206 || status == 416,
        ),
      );
    } on DioException catch (e) {
      throw SfmApiException.from(e);
    }
    final bytes = response.data ?? const <int>[];
    return Uint8List.fromList(switch (response.statusCode) {
      206 => bytes.take(length).toList(),
      // A server that ignores Range sends everything.
      200 => bytes.sublist(min(start, bytes.length), min(start + length, bytes.length)),
      _ => const <int>[], // 416: start is past the end
    });
  }

  /// Writes a signed content URL to destinationPath. A partial file there is continued with
  /// Range and `If-Range: "<etag>"`; a 200 instead of 206 means the file changed and it starts
  /// over. Without etag a partial file cannot be checked and is downloaded again. onProgress gets
  /// the bytes written so far and the size of the file (-1 when unknown).
  Future<void> downloadTo(
    Uri contentUrl,
    String destinationPath, {
    String? etag,
    void Function(int received, int total)? onProgress,
    CancelToken? cancel,
  }) async {
    final destination = File(destinationPath);
    await destination.parent.create(recursive: true);
    var have = etag != null && destination.existsSync() ? destination.lengthSync() : 0;
    for (;;) {
      final response = await _getContent(contentUrl, from: have, etag: etag, cancel: cancel);
      final body = response.data!;
      final range = response.headers.value('content-range');
      switch (response.statusCode) {
        case 206:
          final (first, size) = _contentRange(range);
          if (first != have) {
            throw SfmApiException(
              SfmErrorKind.protocol,
              status: 206,
              code: 'unexpected_range',
              detail: 'asked for bytes from $have, got $range',
            );
          }
          return _write(body.stream, destination, from: have, total: size, onProgress: onProgress);
        case 416:
          await body.stream.drain<void>();
          final (_, size) = _contentRange(range);
          if (have > 0 && size == have) {
            onProgress?.call(have, size);
            return; // complete already
          }
          if (have == 0) {
            throw const SfmApiException(
              SfmErrorKind.protocol,
              status: 416,
              code: 'unexpected_range',
            );
          }
          have = 0; // longer than the content: not a part of it, start over
        default:
          final length = int.tryParse(response.headers.value('content-length') ?? '') ?? -1;
          return _write(body.stream, destination, from: 0, total: length, onProgress: onProgress);
      }
    }
  }

  /// The content from byte from on, with If-Range when from > 0. A response other than 200, 206
  /// or 416 is an SfmApiException with the problem the server sent.
  Future<Response<ResponseBody>> _getContent(
    Uri url, {
    required int from,
    required String? etag,
    required CancelToken? cancel,
  }) async {
    final Response<ResponseBody> response;
    try {
      response = await _api.plain.getUri<ResponseBody>(
        url,
        cancelToken: cancel,
        options: Options(
          responseType: ResponseType.stream,
          headers: {
            if (from > 0) 'range': 'bytes=$from-',
            if (from > 0 && etag != null) 'if-range': '"$etag"',
          },
          validateStatus: (_) => true,
        ),
      );
    } on DioException catch (e) {
      throw SfmApiException.from(e);
    }
    final status = response.statusCode ?? 0;
    if (status == 200 || status == 206 || status == 416) {
      return response;
    }
    // Read the problem the server sent (a few KiB at most) for its code.
    final problem = BytesBuilder(copy: false);
    await for (final chunk in response.data!.stream) {
      problem.add(chunk);
      if (problem.length > 64 * 1024) {
        break;
      }
    }
    throw SfmApiException.from(
      DioException.badResponse(
        statusCode: status,
        requestOptions: response.requestOptions,
        response: Response<Object?>(
          requestOptions: response.requestOptions,
          statusCode: status,
          headers: response.headers,
          data: problem.takeBytes(),
        ),
      ),
    );
  }

  Future<void> _write(
    Stream<List<int>> stream,
    File destination, {
    required int from,
    required int total,
    required void Function(int received, int total)? onProgress,
  }) async {
    final sink = destination.openWrite(mode: from > 0 ? FileMode.append : FileMode.write);
    var received = from;
    try {
      await for (final chunk in stream) {
        sink.add(chunk);
        received += chunk.length;
        onProgress?.call(received, total);
      }
    } on DioException catch (e) {
      throw SfmApiException.from(e); // cancelled or cut: the partial file stays to be continued
    } on FileSystemException {
      rethrow; // the disk, not the network: the transfer manager tells them apart
    } on IOException catch (e) {
      // The connection closed mid-body; dio passes such stream errors on as they are.
      throw SfmApiException.from(e);
    } finally {
      await sink.close();
    }
  }
}

/// The first byte and the complete length of a Content-Range header (`bytes 4-9/10` or
/// `bytes */10`); -1 for what it does not say.
(int, int) _contentRange(String? header) {
  final match = RegExp(r'^bytes (?:(\d+)-\d+|\*)/(\d+|\*)$').firstMatch(header?.trim() ?? '');
  if (match == null) {
    return (-1, -1);
  }
  return (int.tryParse(match[1] ?? '') ?? -1, int.tryParse(match[2]!) ?? -1);
}
