// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:convert';
import 'dart:io';

import 'package:dio/dio.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/testing.dart';
import 'package:test/test.dart';

import 'support.dart';

void main() {
  late SfmFakeServer server;
  late FakeAccount admin;
  late SfmApi api;
  late Directory dir;
  setUp(() async {
    server = SfmFakeServer();
    admin = server.seedAdmin();
    api = apiFor(server, MemoryTokenStore());
    await signIn(api);
    dir = await Directory.systemTemp.createTemp('sfm-tus');
  });
  tearDown(() async {
    api.close();
    await server.close();
    await dir.delete(recursive: true);
  });

  String writeFile(String name, List<int> bytes) =>
      (File('${dir.path}/$name')..writeAsBytesSync(bytes)).path;
  Map<String, String> metadataOf(FakeRequest r) => {
    for (final pair in r.header('upload-metadata')!.split(','))
      pair.split(' ')[0]: utf8.decode(base64.decode(pair.split(' ')[1])),
  };
  List<int> bytes(int n) => List<int>.generate(n, (i) => i % 251);

  test('creation carries metadata and the token; PATCH carries neither', () async {
    final path = writeFile('a.bin', bytes(40));
    final created = await api.uploads.create(
      name: 'a.bin',
      length: 40,
      parentId: admin.rootId,
      clientMTime: DateTime.utc(2023, 5, 1, 12).toLocal(),
    );
    expect(created.url.toString(), startsWith('http://fake.test/v1/uploads/'));
    final done = await api.uploads.send(created, path);
    expect(done.finished, isTrue);
    final post = server.requests.singleWhere(
      (r) => r.method == 'POST' && r.uri.path == '/v1/uploads',
    );
    expect(post.header('authorization'), startsWith('Bearer '));
    expect(post.header('tus-resumable'), '1.0.0');
    expect(metadataOf(post), {
      'name': 'a.bin',
      'parent_id': admin.rootId,
      'client_mtime': '2023-05-01T12:00:00.000Z',
      'on_conflict': 'version',
    });
    final patches = server.requests.where((r) => r.method == 'PATCH').toList();
    expect(patches.map((r) => r.header('authorization')), everyElement(isNull));
    expect(server.nodeAt(admin, '/a.bin')!.id, done.fileId);
    expect(server.contentOf(done.fileId!), bytes(40));
    expect(server.nodeAt(admin, '/a.bin')!.clientMTime, DateTime.utc(2023, 5, 1, 12));
  });

  test('sends in chunks and reports progress', () async {
    final path = writeFile('b.bin', bytes(40));
    final progress = <int>[];
    final created = await api.uploads.create(name: 'b.bin', length: 40, parentId: admin.rootId);
    await api.uploads.send(
      created,
      path,
      chunkSize: 16,
      onProgress: (sent, total) => progress.add(sent),
    );
    expect(
      server.requests.where((r) => r.method == 'PATCH').map((r) => r.header('upload-offset')),
      ['0', '16', '32'],
    );
    expect(progress, [16, 32, 40]);
    final patches = server.requests.where((r) => r.method == 'PATCH');
    expect(patches.map((r) => r.header('content-length')), ['16', '16', '8']);
  });

  test('an interrupted PATCH resumes from the offset HEAD reports', () async {
    final path = writeFile('c.bin', bytes(40));
    final created = await api.uploads.create(name: 'c.bin', length: 40, parentId: admin.rootId);
    server.failPatchAfter(20);
    await expectLater(api.uploads.send(created, path), throwsA(apiError(SfmErrorKind.network)));
    final status = await api.uploads.status(created.url);
    expect((status.offset, status.finished), (20, false));
    final done = await api.uploads.send(status, path);
    expect(server.contentOf(done.fileId!), bytes(40));
    expect(server.requests.where((r) => r.method == 'PATCH').last.header('upload-offset'), '20');
    expect(server.count('POST', '/v1/uploads'), 1);
  });

  test('a finished upload is not sent again', () async {
    final path = writeFile('d.bin', bytes(8));
    final done = await api.uploads.send(
      await api.uploads.create(name: 'd.bin', length: 8, parentId: admin.rootId),
      path,
    );
    final patches = server.requests.where((r) => r.method == 'PATCH').length;
    final status = await api.uploads.status(done.url);
    expect((status.finished, status.fileId, status.offset), (true, done.fileId, 8));
    expect((await api.uploads.send(status, path)).fileId, done.fileId);
    expect(server.requests.where((r) => r.method == 'PATCH').length, patches);
  });

  test('an empty file is finished at creation', () async {
    final created = await api.uploads.create(name: 'empty.txt', length: 0, parentId: admin.rootId);
    expect(created.finished, isTrue);
    expect(server.requests.where((r) => r.method == 'PATCH'), isEmpty);
  });

  test('on_conflict fail reports name_conflict at the last PATCH', () async {
    server.seedFile(admin, admin.rootId, 'e.txt', [1]);
    final path = writeFile('e.txt', bytes(4));
    final created = await api.uploads.create(
      name: 'e.txt',
      length: 4,
      parentId: admin.rootId,
      onConflict: 'fail',
    );
    await expectLater(
      api.uploads.send(created, path),
      throwsA(apiError(SfmErrorKind.conflict, 'name_conflict')),
    );
  });

  test('an upload above the server limit is tooLarge', () async {
    server.maxUploadBytes = 10;
    await expectLater(
      api.uploads.create(name: 'big.bin', length: 11, parentId: admin.rootId),
      throwsA(apiError(SfmErrorKind.tooLarge, 'upload_too_large')),
    );
  });

  test('a stale offset is corrected from the server', () async {
    final path = writeFile('h.bin', bytes(40));
    final created = await api.uploads.create(name: 'h.bin', length: 40, parentId: admin.rootId);
    server.failPatchAfter(20);
    await expectLater(api.uploads.send(created, path), throwsA(apiError(SfmErrorKind.network)));
    final done = await api.uploads.send(created, path); // still says offset 0
    expect(server.contentOf(done.fileId!), bytes(40));
    expect(
      server.requests.where((r) => r.method == 'PATCH').map((r) => r.header('upload-offset')),
      ['0', '0', '20'],
    );
    expect((await api.files.versions(done.fileId!)).single.device, 'test');
  });

  test('abandon frees an unfinished upload, and uploads expire', () async {
    final created = await api.uploads.create(name: 'f.bin', length: 4, parentId: admin.rootId);
    await api.uploads.abandon(created.url);
    await expectLater(
      api.uploads.status(created.url),
      throwsA(apiError(SfmErrorKind.notFound, 'upload_not_found')),
    );
    await api.uploads.abandon(created.url); // gone already: nothing to do
    final later = await api.uploads.create(
      name: 'g.txt',
      length: 4,
      spaceId: admin.spaceId,
      contentType: 'text/markdown',
    );
    expect(metadataOf(server.requests.last), {
      'name': 'g.txt',
      'space_id': admin.spaceId,
      'on_conflict': 'version',
      'content_type': 'text/markdown',
    });
    final done = await api.uploads.send(later, writeFile('g.txt', bytes(4)));
    expect((await api.files.file(done.fileId!)).mime, 'text/markdown');
    await expectLater(
      api.uploads.abandon(done.url),
      throwsA(apiError(SfmErrorKind.conflict, 'upload_finished')),
    );
    final old = await api.uploads.create(name: 'i.bin', length: 4);
    server.advance(const Duration(days: 7)); // SFM_UPLOAD_TTL
    await expectLater(
      api.uploads.status(old.url),
      throwsA(apiError(SfmErrorKind.notFound, 'upload_not_found')),
    );
  });

  test('on_conflict rename and version; a trashed folder sends the file to the root', () async {
    final path = writeFile('j.txt', bytes(3));
    Future<String> upload(String name, {String? parentId, String onConflict = 'version'}) async {
      final created = await api.uploads.create(
        name: name,
        length: 3,
        parentId: parentId ?? admin.rootId,
        onConflict: onConflict,
      );
      return (await api.uploads.send(created, path)).fileId!;
    }

    final first = await upload('j.txt');
    expect(await upload('j.txt'), first);
    expect(server.versionCountOf(first), 2);
    final renamed = await upload('j.txt', onConflict: 'rename');
    expect((await api.files.file(renamed)).name, 'j (2).txt');
    final docs = server.seedFolder(admin, admin.rootId, 'Docs');
    final created = await api.uploads.create(name: 'k.txt', length: 3, parentId: docs.id);
    await api.nodes.trash(docs.id);
    final done = await api.uploads.send(created, path);
    expect(server.nodeAt(admin, '/k.txt')!.id, done.fileId);
  });

  test('answers that break the protocol are errors, not loops', () async {
    final path = writeFile('l.bin', bytes(8));
    final created = await api.uploads.create(name: 'l.bin', length: 8, parentId: admin.rootId);
    final uploadPath = created.url.path;
    await expectLater(api.uploads.send(created, path, chunkSize: 0), throwsA(isA<RangeError>()));
    server.failNext('PATCH', uploadPath, FakeResponse(204, headers: {'upload-offset': '0'}));
    await expectLater(
      api.uploads.send(created, path),
      throwsA(apiError(SfmErrorKind.protocol, 'unexpected_offset')),
    );
    final whole = TusUpload(url: created.url, length: 8, offset: 8);
    server.failNext('PATCH', uploadPath, FakeResponse(204, headers: {'upload-offset': '8'}));
    server.failNext(
      'HEAD',
      uploadPath,
      FakeResponse(200, headers: {'upload-offset': '8', 'upload-length': '8'}),
    );
    await expectLater(
      api.uploads.send(whole, path),
      throwsA(apiError(SfmErrorKind.protocol, 'upload_not_finished')),
    );
    server.failNext('HEAD', uploadPath, FakeResponse(200));
    await expectLater(
      api.uploads.status(created.url),
      throwsA(apiError(SfmErrorKind.protocol, 'no_upload_offset')),
    );
    server.failNext('POST', '/v1/uploads', FakeResponse(201));
    await expectLater(
      api.uploads.create(name: 'm.bin', length: 1),
      throwsA(apiError(SfmErrorKind.protocol, 'no_upload_location')),
    );
    final larger = TusUpload(url: created.url, length: 9, offset: 0);
    await expectLater(
      api.uploads.send(larger, writeFile('n.bin', bytes(9))),
      throwsA(apiError(SfmErrorKind.tooLarge, 'upload_too_large')),
    );
    final bare = Dio()..httpClientAdapter = server.adapter();
    final head = await bare.headUri<void>(
      created.url,
      options: Options(validateStatus: (status) => true),
    );
    expect((head.statusCode, head.headers.value('tus-version')), (412, '1.0.0'));
    expect((await api.uploads.send(created, path)).finished, isTrue); // it still works
  });

  test(
    'bytes that all arrived before a drop become the file at HEAD, and at a repeated PATCH',
    () async {
      final path = writeFile('o.bin', bytes(8));
      final created = await api.uploads.create(name: 'o.bin', length: 8, parentId: admin.rootId);
      server.failPatchAfter(8);
      await expectLater(api.uploads.send(created, path), throwsA(apiError(SfmErrorKind.network)));
      final status = await api.uploads.status(created.url);
      expect(status.finished, isTrue);
      expect(server.contentOf(status.fileId!), bytes(8));
      final again = await api.uploads.send(TusUpload(url: created.url, length: 8, offset: 8), path);
      expect(again.fileId, status.fileId);
    },
  );
}
