// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:convert';
import 'dart:math';
import 'dart:typed_data';

import 'fake_accounts.dart';
import 'fake_files.dart';
import 'fake_router.dart';
import 'fake_server.dart';

class _Upload {
  _Upload({
    required this.account,
    required this.length,
    required this.parentId,
    required this.name,
    required this.mime,
    required this.clientMTime,
    required this.onConflict,
    required this.device,
    required this.expiresAt,
  });

  final FakeAccount account;
  final int length;
  final String parentId;
  final String name;
  final String? mime;
  final DateTime? clientMTime;
  final String onConflict; // version | rename | fail
  final String device;
  final DateTime expiresAt;
  final BytesBuilder data = BytesBuilder();
  String? fileId; // once the upload became a file
  String? versionId;

  int get offset => data.length;
  bool get finished => fileId != null;
}

/// The tus uploads of the fake server (P02 part A, Task 15): tusd's protocol with SFM's hooks.
/// The creation needs the bearer token; the upload URL holds a secret and is the credential of
/// HEAD, PATCH and DELETE; the upload becomes a file when its last byte arrives.
class FakeTus {
  FakeTus(this._server);

  /// How long an upload lives (SFM_UPLOAD_TTL).
  static const ttl = Duration(hours: 168);

  final SfmFakeServer _server;
  final Map<String, _Upload> _uploads = {}; // by secret
  final Random _random = Random();
  int? _failAfter;

  /// The next PATCH stores bytes of its body and then the connection drops.
  void failPatchAfter(int bytes) => _failAfter = bytes;

  void register(FakeRouter router) {
    router
      ..add('OPTIONS', '/v1/uploads', (r, p) => _options())
      ..add(
        'POST',
        '/v1/uploads',
        (r, p) => _version(r) ?? _server.authorized(r, (c) => _create(r, c)),
      )
      ..add('HEAD', '/v1/uploads/{secret}', (r, p) => _version(r) ?? _head(p['secret']!))
      ..add('PATCH', '/v1/uploads/{secret}', (r, p) => _version(r) ?? _patch(r, p['secret']!))
      ..add('DELETE', '/v1/uploads/{secret}', (r, p) => _version(r) ?? _delete(p['secret']!));
  }

  FakeResponse _options() => FakeResponse(
    200,
    headers: {
      'tus-resumable': '1.0.0',
      'tus-version': '1.0.0',
      'tus-extension': 'creation,termination',
      'tus-max-size': '${_server.maxUploadBytes}',
    },
  );

  FakeResponse _create(FakeRequest r, FakeCaller c) {
    final length = int.tryParse(r.header('upload-length') ?? '');
    if (length == null || length < 0) {
      return _tusError(400, 'ERR_INVALID_UPLOAD_LENGTH', 'missing or invalid Upload-Length header');
    }
    if (length > _server.maxUploadBytes) {
      return _tusError(413, 'ERR_MAX_SIZE_EXCEEDED', 'maximum size exceeded');
    }
    final meta = _metadata(r.header('upload-metadata'));
    final name = FakeFiles.cleanName(meta['name'] ?? meta['filename'] ?? '');
    if (name == null) {
      return FakeResponse.problem(422, 'invalid_name', detail: 'the name is not valid');
    }
    final onConflict = meta['on_conflict'] ?? '';
    if (!const {'', 'version', 'rename', 'fail'}.contains(onConflict)) {
      return FakeResponse.problem(
        422,
        'invalid_on_conflict',
        detail: 'on_conflict must be version, rename or fail',
      );
    }
    final mtime = meta['client_mtime'] ?? '';
    final clientMTime = mtime.isEmpty ? null : DateTime.tryParse(mtime)?.toUtc();
    if (mtime.isNotEmpty && clientMTime == null) {
      return FakeResponse.problem(
        422,
        'invalid_client_mtime',
        detail: 'client_mtime must be an RFC 3339 time',
      );
    }
    final (parentId, refused) = _server.files.uploadTarget(
      c.account,
      meta['parent_id'],
      meta['space_id'],
    );
    if (refused != null) {
      return refused;
    }
    final type = meta['content_type'] ?? meta['filetype'] ?? '';
    final secret = base64Url
        .encode([for (var i = 0; i < 32; i++) _random.nextInt(256)])
        .replaceAll('=', '');
    final upload = _uploads[secret] = _Upload(
      account: c.account,
      length: length,
      parentId: parentId!,
      name: name,
      mime: RegExp(r'^[\w.+-]+/[\w.+-]+$').hasMatch(type) ? type : null, // unreadable: worked out
      clientMTime: clientMTime,
      onConflict: onConflict.isEmpty ? 'version' : onConflict,
      device: _server.accounts.deviceNameOf(c.sessionId) ?? '',
      expiresAt: _server.now.add(ttl),
    );
    // An empty upload is complete at once.
    final refusedAtFinish = length == 0 ? _finish(upload) : null;
    return refusedAtFinish ??
        FakeResponse(
          201,
          headers: {
            'tus-resumable': '1.0.0',
            'location': '/v1/uploads/$secret',
            ..._finishedHeaders(upload),
          },
        );
  }

  FakeResponse _head(String secret) {
    final upload = _live(secret);
    if (upload == null) {
      return _notFound();
    }
    // Complete but not a file yet: a finish that failed before is tried again.
    final refused = !upload.finished && upload.offset == upload.length ? _finish(upload) : null;
    return refused ??
        FakeResponse(
          200,
          headers: {
            'tus-resumable': '1.0.0',
            'cache-control': 'no-store',
            'upload-offset': '${upload.offset}',
            'upload-length': '${upload.length}',
            ..._finishedHeaders(upload),
          },
        );
  }

  FakeResponse _patch(FakeRequest r, String secret) {
    final upload = _live(secret);
    if (upload == null) {
      return _notFound();
    }
    final offset = r.header('upload-offset');
    if (upload.finished) {
      // The answer to a repeated final PATCH; anything else is too late.
      return offset == '${upload.length}' ? _patched(upload) : _finishedAlready();
    }
    if (r.header('content-type') != 'application/offset+octet-stream') {
      return _tusError(415, 'ERR_INVALID_CONTENT_TYPE', 'missing or invalid Content-Type header');
    }
    if (offset != '${upload.offset}') {
      return _tusError(409, 'ERR_MISMATCHED_OFFSET', 'mismatched offset');
    }
    if (r.body.length > upload.length - upload.offset) {
      return _tusError(413, 'ERR_UPLOAD_SIZE_EXCEEDED', "upload's size exceeded");
    }
    final failAfter = _failAfter;
    if (failAfter != null) {
      _failAfter = null;
      upload.data.add(r.body.take(failAfter).toList());
      return FakeResponse.connectionLost();
    }
    upload.data.add(r.body);
    final refused = upload.offset == upload.length ? _finish(upload) : null;
    return refused ?? _patched(upload);
  }

  FakeResponse _delete(String secret) {
    final upload = _live(secret);
    if (upload == null) {
      return _notFound();
    }
    if (upload.finished) {
      return _finishedAlready();
    }
    _uploads.remove(secret);
    return FakeResponse(204, headers: {'tus-resumable': '1.0.0'});
  }

  /// Turns a complete upload into a file version (P02A's Finish); the problem when that fails.
  FakeResponse? _finish(_Upload upload) {
    final (file, versionId, refused) = _server.files.putFile(
      upload.account,
      _server.files.uploadDestination(upload.account, upload.parentId),
      upload.name,
      upload.data.toBytes(),
      onConflict: upload.onConflict,
      mime: upload.mime,
      clientMTime: upload.clientMTime,
      device: upload.device,
    );
    if (refused != null) {
      return refused;
    }
    upload
      ..fileId = file!.id
      ..versionId = versionId;
    return null;
  }

  _Upload? _live(String secret) {
    final upload = _uploads[secret];
    return upload != null && _server.now.isBefore(upload.expiresAt) ? upload : null;
  }

  FakeResponse _patched(_Upload upload) => FakeResponse(
    204,
    headers: {
      'tus-resumable': '1.0.0',
      'upload-offset': '${upload.offset}',
      ..._finishedHeaders(upload),
    },
  );

  Map<String, String> _finishedHeaders(_Upload upload) => {
    if (upload.finished) 'sfm-file-id': upload.fileId!,
    if (upload.finished) 'sfm-version-id': upload.versionId!,
  };

  /// 412 unless the request says Tus-Resumable 1.0.0, as tusd's middleware answers.
  FakeResponse? _version(FakeRequest r) => r.header('tus-resumable') == '1.0.0'
      ? null
      : FakeResponse(
          412,
          headers: {'content-type': 'text/plain; charset=utf-8', 'tus-version': '1.0.0'},
          body: Stream.value(
            utf8.encode(
              'ERR_UNSUPPORTED_VERSION: missing, invalid or unsupported Tus-Resumable header\n',
            ),
          ),
        );
}

/// tusd's own errors are text: `<code>: <message>`.
FakeResponse _tusError(int status, String code, String message) =>
    FakeResponse.text(status, '$code: $message\n');

FakeResponse _notFound() =>
    FakeResponse.problem(404, 'upload_not_found', detail: 'no such upload, or it has expired');

FakeResponse _finishedAlready() => FakeResponse.problem(
  409,
  'upload_finished',
  detail: 'the upload is finished and became a file',
);

/// The pairs of an Upload-Metadata header ("key base64,key2 base64"); a value that is not base64
/// of UTF-8 text is left out.
Map<String, String> _metadata(String? header) {
  final meta = <String, String>{};
  for (final pair in (header ?? '').split(',')) {
    final parts = pair.trim().split(' ');
    if (parts.first.isEmpty) {
      continue;
    }
    try {
      meta[parts.first] = parts.length > 1 ? utf8.decode(base64.decode(parts[1])) : '';
    } on FormatException {
      continue;
    }
  }
  return meta;
}
