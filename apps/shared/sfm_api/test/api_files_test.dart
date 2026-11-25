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
  setUp(() async {
    server = SfmFakeServer();
    admin = server.seedAdmin();
    api = apiFor(server, MemoryTokenStore());
    await signIn(api);
  });
  tearDown(() async {
    api.close();
    await server.close();
  });

  test('children list folders first, sort and page', () async {
    final docs = server.seedFolder(admin, admin.rootId, 'Docs');
    server.seedFolder(admin, docs.id, 'b');
    server.seedFile(admin, docs.id, 'a.txt', utf8.encode('abc'));
    server.seedFile(admin, docs.id, 'c.txt', utf8.encode('0123456789'));
    final first = await api.nodes.children(docs.id, limit: 2);
    expect(first.items.map((n) => n.name), ['b', 'a.txt']);
    expect(first.items.map((n) => n.file?.name), [null, 'a.txt']);
    expect((await api.nodes.node(first.items.last.id)).file, isNull);
    expect(first.nextCursor, isNotNull);
    final second = await api.nodes.children(docs.id, limit: 2, cursor: first.nextCursor);
    expect(second.items.map((n) => n.name), ['c.txt']);
    expect(second.nextCursor, isNull);
    expect((await api.nodes.children(docs.id, sort: ApiNodeSort.size)).items.map((n) => n.name), [
      'b',
      'c.txt',
      'a.txt',
    ]);
    expect((await api.nodes.node(docs.id)).ancestors!.map((a) => a.id), [admin.rootId]);
  });

  test('renaming onto a sibling name, in any case, is a name_conflict', () async {
    server.seedFile(admin, admin.rootId, 'a.txt', [1]);
    final c = server.seedFile(admin, admin.rootId, 'c.txt', [2]);
    await expectLater(
      api.nodes.rename(c.id, 'A.TXT'),
      throwsA(apiError(SfmErrorKind.conflict, 'name_conflict')),
    );
    expect((await api.nodes.rename(c.id, 'C.txt')).name, 'C.txt');
  });

  test('move, copy, trash, restore and purge', () async {
    final docs = server.seedFolder(admin, admin.rootId, 'Docs');
    final a = server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('abc'));
    expect((await api.nodes.move(a.id, docs.id)).parentId, docs.id);
    final copy = await api.nodes.copy(a.id, docs.id);
    expect(copy.name, 'a (2).txt');
    await api.nodes.trash(a.id);
    expect((await api.nodes.children(docs.id)).items.map((n) => n.name), ['a (2).txt']);
    expect((await api.nodes.trashed()).items.map((n) => n.id), [a.id]);
    expect((await api.nodes.restore(a.id)).trashedAt, isNull);
    await api.nodes.trash(a.id);
    await api.nodes.purge(a.id);
    expect((await api.nodes.trashed()).items, isEmpty);
    await expectLater(
      api.nodes.node(a.id),
      throwsA(apiError(SfmErrorKind.notFound, 'node_not_found')),
    );
  });

  test(
    'restoring never clashes: a free name, or the root when the folder is in the trash',
    () async {
      final docs = server.seedFolder(admin, admin.rootId, 'Docs');
      final a = server.seedFile(admin, docs.id, 'a.txt', [1]);
      await api.nodes.trash(a.id);
      server.seedFile(admin, docs.id, 'a.txt', [2]);
      expect((await api.nodes.restore(a.id)).name, 'a (2).txt');
      final b = server.seedFile(admin, docs.id, 'b.txt', [3]);
      await api.nodes.trash(b.id);
      await api.nodes.trash(docs.id);
      final restored = await api.nodes.restore(b.id);
      expect((restored.parentId, restored.name), (admin.rootId, 'b.txt'));
      await expectLater(
        api.nodes.restore(a.id),
        throwsA(apiError(SfmErrorKind.conflict, 'trashed_with_parent')),
      );
      server.advance(const Duration(minutes: 1));
      await api.nodes.trash(b.id);
      final first = await api.nodes.trashed(limit: 1);
      expect(first.items.map((n) => n.name), ['b.txt']); // newest first
      final rest = await api.nodes.trashed(cursor: first.nextCursor);
      expect(rest.items.map((n) => n.name), ['Docs']);
    },
  );

  test('the signed content URL is absolute and works without a token', () async {
    final a = server.seedFile(
      admin,
      admin.rootId,
      'relatório.pdf',
      utf8.encode('%PDF-1.7 abc'),
      mime: 'application/pdf',
    );
    final file = await api.files.file(a.id);
    expect(file.path, '/relatório.pdf');
    expect(file.mediaKind, ApiMediaKind.document);
    final url = api.files.contentUri(file);
    expect(url.toString(), startsWith('http://fake.test/v1/files/${a.id}/content?t='));
    expect(api.files.contentUri(file, download: true).queryParameters['download'], 'true');
    final anonymous = Dio()..httpClientAdapter = server.adapter();
    final res = await anonymous.getUri<List<int>>(
      url,
      options: Options(responseType: ResponseType.bytes),
    );
    expect(utf8.decode(res.data!), '%PDF-1.7 abc');
    final saved = await anonymous.getUri<List<int>>(
      api.files.contentUri(file, download: true),
      options: Options(responseType: ResponseType.bytes),
    );
    expect(saved.headers.value('content-disposition'), startsWith('attachment;'));
    final cached = await anonymous.getUri<List<int>>(
      url,
      options: Options(
        headers: {'if-none-match': '"${file.sha256}"'},
        validateStatus: (status) => status == 304,
      ),
    );
    expect(cached.statusCode, 304);
  });

  test('readRange returns the requested bytes', () async {
    final a = server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('0123456789'));
    final url = api.files.contentUri(await api.files.file(a.id));
    expect(utf8.decode(await api.files.readRange(url, start: 2, length: 3)), '234');
    expect(server.requests.last.header('range'), 'bytes=2-4');
    expect(utf8.decode(await api.files.readRange(url, start: 8, length: 10)), '89');
    expect(await api.files.readRange(url, start: 10, length: 2), isEmpty);
    final whole = FakeResponse.bytes(200, utf8.encode('0123456789'), contentType: 'text/plain');
    server.failNext('GET', '/v1/files/${a.id}/content', whole); // a server that ignores Range
    expect(utf8.decode(await api.files.readRange(url, start: 2, length: 3)), '234');
    final more = FakeResponse(
      206,
      headers: {'content-range': 'bytes 2-9/10'},
      body: Stream.value(utf8.encode('23456789')),
    );
    server.failNext('GET', '/v1/files/${a.id}/content', more); // more than was asked
    expect(utf8.decode(await api.files.readRange(url, start: 2, length: 3)), '234');
  });

  test('downloadTo continues a partial file and restarts a changed one', () async {
    final a = server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('0123456789'));
    final file = await api.files.file(a.id);
    final dir = await Directory.systemTemp.createTemp('sfm');
    addTearDown(() => dir.delete(recursive: true));
    final dest = File('${dir.path}/a.txt')..writeAsStringSync('0123');
    await api.files.downloadTo(api.files.contentUri(file), dest.path, etag: file.sha256);
    expect(dest.readAsStringSync(), '0123456789');
    final get = server.requests.lastWhere((r) => r.uri.path.endsWith('/content'));
    expect(
      (get.header('range'), get.header('if-range'), get.header('authorization')),
      ('bytes=4-', '"${file.sha256}"', null),
    );
    dest.writeAsStringSync('zz');
    await api.files.downloadTo(api.files.contentUri(file), dest.path, etag: 'stale');
    expect(dest.readAsStringSync(), '0123456789');
  });

  test('downloadTo knows a complete file, reports progress and refuses bad answers', () async {
    final a = server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('0123456789'));
    final file = await api.files.file(a.id);
    final url = api.files.contentUri(file);
    final dir = await Directory.systemTemp.createTemp('sfm');
    addTearDown(() => dir.delete(recursive: true));
    final dest = File('${dir.path}/sub/a.txt');
    final progress = <(int, int)>[];
    await api.files.downloadTo(
      url,
      dest.path,
      etag: file.sha256,
      onProgress: (received, total) => progress.add((received, total)),
    );
    expect((dest.readAsStringSync(), progress.last), ('0123456789', (10, 10)));
    await api.files.downloadTo(url, dest.path, etag: file.sha256); // 416: complete already
    expect(server.requests.last.header('range'), 'bytes=10-');
    expect(dest.readAsStringSync(), '0123456789');
    dest.writeAsStringSync('0123456789abcd'); // longer than the content: not a part of it
    await api.files.downloadTo(url, dest.path, etag: file.sha256);
    expect(dest.readAsStringSync(), '0123456789');
    dest.writeAsStringSync('xx');
    await api.files.downloadTo(url, dest.path); // without etag the part cannot be checked
    expect((dest.readAsStringSync(), server.requests.last.header('range')), ('0123456789', null));
    dest.writeAsStringSync('0123');
    final content = '/v1/files/${a.id}/content';
    server.failNext(
      'GET',
      content,
      FakeResponse(206, headers: {'content-range': 'bytes 0-9/10'}, body: Stream.value([0x30])),
    );
    await expectLater(
      api.files.downloadTo(url, dest.path, etag: file.sha256),
      throwsA(apiError(SfmErrorKind.protocol, 'unexpected_range')),
    );
    expect(dest.readAsStringSync(), '0123');
    server.failNext('GET', content, FakeResponse(416, headers: {'content-range': 'bytes */10'}));
    await expectLater(
      api.files.downloadTo(url, '${dir.path}/b.txt'),
      throwsA(apiError(SfmErrorKind.protocol, 'unexpected_range')),
    );
    server.advance(const Duration(hours: 7));
    await expectLater(
      api.files.downloadTo(url, dest.path),
      throwsA(apiError(SfmErrorKind.unauthenticated, 'unauthenticated')),
    );
    await expectLater(
      api.files.readRange(url, length: 1),
      throwsA(apiError(SfmErrorKind.unauthenticated, 'unauthenticated')),
    );
  });

  test('thumbnails are null when the server has none', () async {
    final txt = server.seedFile(admin, admin.rootId, 'a.txt', [1]);
    final png = server.seedFile(admin, admin.rootId, 'p.png', [1, 2, 3], mime: 'image/png');
    expect(await api.files.thumbnail(txt.id), isNull);
    expect(await api.files.thumbnail(png.id, size: 1024), isNotEmpty);
    expect(server.requests.last.uri.queryParameters['size'], '1024');
    final docs = server.seedFolder(admin, admin.rootId, 'Docs');
    await expectLater(
      api.files.thumbnail(docs.id),
      throwsA(apiError(SfmErrorKind.notFound, 'file_not_found')),
    );
    await expectLater(
      api.files.thumbnail(png.id, size: 300),
      throwsA(apiError(SfmErrorKind.invalid, 'invalid_size')),
    );
  });

  test('tags keep the source the AI gave and favorites filter the listing', () async {
    final a = server.seedFile(admin, admin.rootId, 'a.txt', [1]);
    server.setAiTags(a.id, ['reajuste', 'imóvel']);
    final tagged = await api.tags.setFileTags(a.id, [
      ApiTagInput(name: 'reajuste', source: ApiTagSource.ai),
      ApiTagInput(name: 'aluguel', source: ApiTagSource.user),
      ApiTagInput(name: 'novo', source: ApiTagSource.ai), // the AI never applied it
    ]);
    expect(tagged.tags.map((t) => (t.name, t.source)), [
      ('aluguel', ApiTagSource.user),
      ('novo', ApiTagSource.user),
      ('reajuste', ApiTagSource.ai),
    ]);
    // imóvel, left out, is rejected: still in the catalogue, on no file.
    expect((await api.tags.list()).map((t) => (t.name, t.files)), [
      ('aluguel', 1),
      ('imóvel', 0),
      ('novo', 1),
      ('reajuste', 1),
    ]);
    expect((await api.files.list(tag: 'aluguel')).items.map((f) => f.id), [a.id]);
    expect((await api.files.list(tag: 'imóvel')).items, isEmpty);
    await api.files.setFavorite(a.id, true);
    expect((await api.files.list(favorite: true)).items.map((f) => f.id), [a.id]);
    await api.files.setFavorite(a.id, false);
    expect((await api.files.list(favorite: true)).items, isEmpty);
    // The analysis never applies a rejected tag again, and keeps to 50 tags a file.
    server.setAiTags(a.id, ['imóvel', 'reajuste']);
    expect((await api.files.file(a.id)).tags.map((t) => t.name), ['aluguel', 'novo', 'reajuste']);
    final b = server.seedFile(admin, admin.rootId, 'b.txt', [2]);
    await api.tags.setFileTags(b.id, [for (var i = 0; i < 49; i++) ApiTagInput(name: 'u$i')]);
    server.setAiTags(b.id, ['x1', 'x2', 'x3']);
    expect((await api.files.file(b.id)).tags.where((t) => t.source == ApiTagSource.ai).length, 1);
  });

  test('versions list newest first and restoring adds a version', () async {
    final a = server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('one'));
    server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('two'));
    final versions = await api.files.versions(a.id);
    expect(versions.map((v) => (v.versionNo, v.current)), [(2, true), (1, false)]);
    expect((await api.files.restoreVersion(a.id, versions.last.id)).versionNo, 3);
    expect(utf8.decode(server.contentOf(a.id)!), 'one');
  });

  test('spaces, new folders, file listings and the tag catalogue', () async {
    expect((await api.nodes.spaces()).map((s) => (s.id, s.rootId, s.kind)), [
      (admin.spaceId, admin.rootId, ApiSpaceKindEnum.personal),
    ]);
    final docs = await api.nodes.createFolder(admin.rootId, 'Docs');
    expect((docs.kind, docs.parentId, docs.name), (ApiNodeKind.folder, admin.rootId, 'Docs'));
    await expectLater(
      api.nodes.createFolder(admin.rootId, 'DOCS'),
      throwsA(apiError(SfmErrorKind.conflict, 'name_conflict')),
    );
    final a = server.seedFile(admin, docs.id, 'a.txt', [1, 2, 3]);
    server.advance(const Duration(minutes: 1));
    final p = server.seedFile(admin, admin.rootId, 'p.png', [1], mime: 'image/png');
    server.advance(const Duration(minutes: 1));
    expect((await api.nodes.copy(a.id, admin.rootId, name: 'b.txt')).name, 'b.txt');
    expect((await api.files.list()).items.map((f) => f.name), ['b.txt', 'p.png', 'a.txt']);
    expect((await api.files.list(sort: ApiFileSort.size)).items.map((f) => f.name), [
      'a.txt',
      'b.txt',
      'p.png',
    ]);
    final one = await api.files.list(sort: ApiFileSort.name, limit: 1);
    expect(one.items.single.name, 'a.txt');
    expect(one.nextCursor, isNotNull);
    final next = await api.files.list(sort: ApiFileSort.name, limit: 1, cursor: one.nextCursor);
    expect(next.items.single.name, 'b.txt');
    expect((await api.files.list(mediaKind: ApiMediaKind.image)).items.map((f) => f.id), [p.id]);
    await expectLater(
      api.files.list(spaceId: '018f3b5e-7c1a-7000-9000-0000ffffffff'),
      throwsA(apiError(SfmErrorKind.notFound, 'space_not_found')),
    );
    expect((await api.tags.create('Aluguel')).files, 0);
    expect((await api.tags.create('aluguel')).name, 'Aluguel'); // the first spelling stays
    for (var i = 0; i < 200; i++) {
      await api.tags.create('t${i.toString().padLeft(3, '0')}');
    }
    final tags = await api.tags.list();
    expect((tags.length, tags.first.name, tags.last.name), (201, 'Aluguel', 't199'));
    expect(server.count('GET', '/v1/tags'), 2);
    expect((await api.tags.list(prefix: 'AL')).map((t) => t.name), ['Aluguel']);
    const elsewhere = '018f3b5e-7c1a-7000-9000-0000ffffffff';
    await expectLater(
      api.tags.list(spaceId: elsewhere),
      throwsA(apiError(SfmErrorKind.notFound, 'space_not_found')),
    );
    await expectLater(
      api.tags.create('x', spaceId: elsewhere),
      throwsA(apiError(SfmErrorKind.notFound, 'space_not_found')),
    );
  });
}
