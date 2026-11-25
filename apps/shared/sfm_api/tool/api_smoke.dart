// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// The Dart API client of the apps against a running stack; make smoke runs it as one of its
/// steps. It reads SFM_SMOKE_URL, SFM_SMOKE_EMAIL and SFM_SMOKE_PASSWORD (the password never comes
/// as an argument and is never printed), and prints `dart api smoke ok`, or
/// `dart api smoke failed: <step>: <error>` and exits with 1.
library;

import 'dart:async';
import 'dart:io';
import 'dart:typed_data';

import 'package:sfm_api/sfm_api.dart';

Future<void> main() async {
  final env = Platform.environment;
  final url = env['SFM_SMOKE_URL'];
  final email = env['SFM_SMOKE_EMAIL'];
  final password = env['SFM_SMOKE_PASSWORD'];
  if (url == null || email == null || password == null) {
    stderr.writeln(
      'dart api smoke failed: setup: '
      'SFM_SMOKE_URL, SFM_SMOKE_EMAIL and SFM_SMOKE_PASSWORD are needed',
    );
    exit(1);
  }
  final base = Uri.parse(url);
  final temp = await Directory.systemTemp.createTemp('sfm-api-smoke');
  var step = 'probe';
  try {
    await _smoke(base, email, password, temp, (name) => step = name);
    stdout.writeln('dart api smoke ok');
    exitCode = 0;
  } on Object catch (e) {
    stderr.writeln('dart api smoke failed: $step: $e');
    exitCode = 1;
  } finally {
    temp.deleteSync(recursive: true);
  }
  exit(exitCode); // open sockets would keep the process alive
}

Future<void> _smoke(
  Uri base,
  String email,
  String password,
  Directory temp,
  void Function(String) step,
) async {
  final info = await SfmApi.probe(base);
  _check(info.apiVersion == ApiServerInfoApiVersionEnum.v1, 'api_version is ${info.apiVersion}');
  _check(info.features.contains('files'), 'files is not among ${info.features}');

  step('login');
  final tokens = MemoryTokenStore();
  final api = SfmApi(baseUrl: base, tokens: tokens);
  try {
    await api.auth.login(
      email: email,
      password: password,
      deviceName: 'dart-smoke',
      platform: ApiPlatform.cli,
    );

    step('folder');
    final root = (await api.nodes.spaces()).first.rootId;
    final stamp = DateTime.now().toUtc().toIso8601String().replaceAll(':', '');
    final folder = await api.nodes.createFolder(root, 'Dart smoke $stamp');

    step('events');
    final stream = api.events();
    final changed = <Object?>{};
    final listening = stream.events.listen((e) {
      if (e.type == 'node.changed') {
        changed.add(e.data['node_id']);
      }
    });
    stream.start();
    try {
      await _until(() => stream.connected, 'the event stream did not connect');
      final child = await api.nodes.createFolder(folder.id, 'events');
      await _until(() => changed.contains(child.id), 'no node.changed for the new folder');
    } finally {
      await listening.cancel();
      await stream.stop();
    }

    step('upload');
    final bytes = Uint8List.fromList([for (var i = 0; i < 307200; i++) i % 251]);
    final source = File('${temp.path}/payload.bin')..writeAsBytesSync(bytes);
    var patches = 0;
    final created = await api.uploads.create(
      name: 'payload.bin',
      length: bytes.length,
      parentId: folder.id,
      contentType: 'application/octet-stream',
    );
    final sent = await api.uploads.send(
      created,
      source.path,
      chunkSize: 131072,
      onProgress: (sent, total) => patches++,
    );
    _check(patches == 3, '$patches PATCH requests instead of 3');
    final fileId = sent.fileId;
    _check(fileId != null, 'the upload became no file');

    step('content');
    final contentUrl = api.resolve((await api.files.file(fileId!)).contentUrl);
    final head = await api.files.readRange(contentUrl, length: 16);
    _check(_same(head, bytes.sublist(0, 16)), 'the first 16 bytes differ');
    final copy = File('${temp.path}/copy.bin');
    await api.files.downloadTo(contentUrl, copy.path);
    _check(_same(copy.readAsBytesSync(), bytes), 'the downloaded copy differs');

    step('refresh');
    final current = (await tokens.read())!;
    final shared = MemoryTokenStore(
      AuthTokens(
        accessToken: current.accessToken,
        refreshToken: current.refreshToken,
        accessExpiresAt: DateTime.now().toUtc().subtract(const Duration(minutes: 1)),
      ),
    );
    final one = SfmApi(baseUrl: base, tokens: shared);
    final two = SfmApi(baseUrl: base, tokens: shared);
    try {
      // Both renew at once; the server's 60 s of tolerance lets the second one through.
      await Future.wait([one.auth.me(), two.auth.me()]);
    } finally {
      one.close();
      two.close();
    }

    step('trash');
    await api.nodes.trash(folder.id);
    await api.nodes.restore(folder.id);

    step('logout');
    final before = (await tokens.read())!;
    await api.auth.logout();
    final old = SfmApi(baseUrl: base, tokens: MemoryTokenStore(before));
    try {
      await old.auth.me();
      throw StateError('me() still answered after logout');
    } on SfmApiException catch (e) {
      _check(e.kind == SfmErrorKind.unauthenticated, 'me() after logout failed as ${e.kind}');
    } finally {
      old.close();
    }
  } finally {
    api.close();
  }
}

void _check(bool ok, String problem) {
  if (!ok) {
    throw StateError(problem);
  }
}

bool _same(List<int> a, List<int> b) {
  if (a.length != b.length) {
    return false;
  }
  for (var i = 0; i < a.length; i++) {
    if (a[i] != b[i]) {
      return false;
    }
  }
  return true;
}

/// Waits up to 10 s for [done].
Future<void> _until(bool Function() done, String problem) async {
  for (var i = 0; i < 100 && !done(); i++) {
    await Future<void>.delayed(const Duration(milliseconds: 100));
  }
  _check(done(), '$problem in 10 s');
}
