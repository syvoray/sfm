// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:convert';
import 'dart:io';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_riverpod/misc.dart' show ProviderException;
import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';

import 'support.dart';

void main() {
  late CoreHarness h;
  late FakeAccount admin;
  late ProviderContainer c;
  setUp(() async {
    h = await CoreHarness.create();
    admin = h.server.seedAdmin();
    c = h.container();
    await signedIn(c);
  });
  tearDown(() => h.dispose());

  test('children are fetched and saved for later', () async {
    final docs = h.server.seedFolder(admin, admin.rootId, 'Docs');
    h.server.seedFile(admin, docs.id, 'a.txt', [1]);
    final page = await c.read(nodesRepositoryProvider).children(docs.id);
    expect(page.offline, isFalse);
    expect(page.value.items.map((n) => n.name), ['a.txt']);
    final serverId = (await c.read(serverConnectionProvider.future)).current!.id;
    expect(await h.cache.entry(serverId, 'children:${docs.id}:name'), isNotNull);
  });

  test('children come from the cache when the server is unreachable', () async {
    final docs = h.server.seedFolder(admin, admin.rootId, 'Docs');
    h.server.seedFile(admin, docs.id, 'a.txt', [1]);
    final repo = c.read(nodesRepositoryProvider);
    await repo.children(docs.id);
    h.server.offline = true;
    final page = await repo.children(docs.id);
    expect((page.offline, page.savedAt), (true, h.server.now));
    expect(page.value.items.map((n) => n.name), ['a.txt']);
  });

  test('each file of a listing carries its SfmFile, also from the cache', () async {
    final docs = h.server.seedFolder(admin, admin.rootId, 'Docs');
    final a = h.server.seedFile(admin, docs.id, 'a.txt', [1]);
    final repo = c.read(nodesRepositoryProvider);
    final online = (await repo.children(docs.id)).value.items.single.file!;
    expect(
      online.contentUrl.toString(),
      startsWith('http://nas.local:8080/v1/files/${a.id}/content?t='),
    );
    h.server.offline = true;
    final cached = await repo.children(docs.id);
    expect((cached.offline, cached.value.items.single.file!.name), (true, 'a.txt'));
  });

  test('with nothing saved, an unreachable server is an error', () async {
    h.server.offline = true;
    await expectLater(
      c.read(nodesRepositoryProvider).children(admin.rootId),
      throwsA(isA<SfmApiException>().having((e) => e.kind, 'kind', SfmErrorKind.network)),
    );
  });

  test('file metadata carries an absolute signed content URL', () async {
    final a = h.server.seedFile(admin, admin.rootId, 'a.txt', [1]);
    final file = (await c.read(filesRepositoryProvider).file(a.id)).value;
    expect(
      file.contentUrl.toString(),
      startsWith('http://nas.local:8080/v1/files/${a.id}/content?t='),
    );
  });

  test('localCopy downloads once and then reuses the cached file', () async {
    final a = h.server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('hello'));
    final repo = c.read(filesRepositoryProvider);
    final file = (await repo.file(a.id)).value;
    final first = await repo.localCopy(file);
    final second = await repo.localCopy(file);
    expect((first, File(first).readAsStringSync()), (second, 'hello'));
    expect(h.server.requests.where((r) => r.uri.path == '/v1/files/${a.id}/content'), hasLength(1));
  });

  test('an expired content URL is renewed once', () async {
    final a = h.server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('hello'));
    final repo = c.read(filesRepositoryProvider);
    final file = (await repo.file(a.id)).value;
    h.server.advance(const Duration(hours: 7));
    expect((await repo.previewText(file)).text, 'hello');
    expect(h.server.count('GET', '/v1/files/${a.id}'), 2);
  });

  test('previewText cuts at maxBytes and says so', () async {
    final a = h.server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('0123456789'));
    final file = (await c.read(filesRepositoryProvider).file(a.id)).value;
    final preview = await c.read(filesRepositoryProvider).previewText(file, maxBytes: 4);
    expect((preview.text, preview.truncated), ('0123', true));
  });

  test('thumbnails are fetched once per version and size', () async {
    final p = h.server.seedFile(admin, admin.rootId, 'p.png', [1, 2], mime: 'image/png');
    final repo = c.read(filesRepositoryProvider);
    await repo.thumbnail(p.id, versionId: 'v1');
    await repo.thumbnail(p.id, versionId: 'v1');
    await repo.thumbnail(p.id, versionId: 'v1', size: 1024);
    expect(
      h.server.requests.where((r) => r.uri.path == '/v1/files/${p.id}/thumbnail'),
      hasLength(2),
    );
  });

  test('setFileTags keeps the AI tags the user did not remove', () async {
    final a = h.server.seedFile(admin, admin.rootId, 'a.txt', [1]);
    h.server.setAiTags(a.id, ['reajuste']); // as the analysis applies it
    final tags = c.read(tagsRepositoryProvider);
    await tags.setFileTags(a.id, const [
      SfmTag(name: 'aluguel', source: SfmTagSource.user),
      SfmTag(name: 'reajuste', source: SfmTagSource.ai),
    ]);
    final file = await tags.setFileTags(a.id, const [
      SfmTag(name: 'reajuste', source: SfmTagSource.ai),
      SfmTag(name: '2023', source: SfmTagSource.user),
    ]);
    // The server lists a file's tags by name.
    expect(file.tags, const [
      SfmTag(name: '2023', source: SfmTagSource.user),
      SfmTag(name: 'reajuste', source: SfmTagSource.ai),
    ]);
  });

  test('spaces and node metadata are kept, the personal root among them', () async {
    final repo = c.read(nodesRepositoryProvider);
    expect(await repo.personalRootId(), admin.rootId);
    final docs = h.server.seedFolder(admin, admin.rootId, 'Docs');
    final online = await repo.node(docs.id);
    expect(online.offline, isFalse);
    expect(online.value.ancestors.map((a) => a.id), [admin.rootId]);
    h.server.offline = true;
    expect((await repo.spaces()).single.rootId, admin.rootId);
    final cached = await repo.node(docs.id);
    expect((cached.offline, cached.value), (true, online.value));
    await expectLater(
      repo.node('018f3b5e-7c1a-7000-9000-0000000000ff'),
      throwsA(isA<SfmApiException>()),
    );
  });

  test('folder changes go through to the server', () async {
    final repo = c.read(nodesRepositoryProvider);
    final docs = await repo.createFolder(admin.rootId, 'Docs');
    final a = h.server.seedFile(admin, admin.rootId, 'a.txt', [1]);
    expect((await repo.rename(a.id, 'b.txt')).name, 'b.txt');
    expect((await repo.move(a.id, docs.id)).parentId, docs.id);
    expect((await repo.copy(a.id, docs.id)).name, 'b (2).txt');
    await repo.trash(a.id);
    expect((await repo.trashed()).items.map((n) => n.id), [a.id]);
    expect((await repo.restore(a.id)).trashedAt, isNull);
    await repo.trash(a.id);
    await repo.purge(a.id);
    expect((await repo.trashed()).items, isEmpty);
    expect(docs.isFolder, isTrue);
  });

  test('pages after the first are never kept nor read from the cache', () async {
    for (var i = 0; i < 101; i++) {
      h.server.seedFile(admin, admin.rootId, 'f$i.txt', [1]);
    }
    final repo = c.read(nodesRepositoryProvider);
    final first = await repo.children(admin.rootId);
    expect(first.value.items, hasLength(100));
    expect(first.value.nextCursor, isNotNull);
    final serverId = (await c.read(serverConnectionProvider.future)).current!.id;
    expect(await h.cache.entry(serverId, 'children:${admin.rootId}:name'), isNotNull);
    final second = await repo.children(admin.rootId, cursor: first.value.nextCursor);
    expect(second.value.items.single.name, 'f99.txt');
    h.server.offline = true;
    await expectLater(
      repo.children(admin.rootId, cursor: first.value.nextCursor),
      throwsA(isA<SfmApiException>()),
    );
  });

  test('file listings filter, sort and fall back to the cache by query', () async {
    final a = h.server.seedFile(admin, admin.rootId, 'a.txt', [1, 2]);
    h.server.advance(const Duration(minutes: 1));
    final p = h.server.seedFile(admin, admin.rootId, 'p.png', [1], mime: 'image/png');
    final repo = c.read(filesRepositoryProvider);
    expect((await repo.list(const SfmFileQuery())).value.items.map((f) => f.id), [p.id, a.id]);
    expect(
      (await repo.list(const SfmFileQuery(sort: SfmFileSort.size))).value.items.map((f) => f.id),
      [a.id, p.id],
    );
    expect(
      (await repo.list(const SfmFileQuery(mediaKind: SfmMediaKind.image))).value.items
          .map((f) => f.id),
      [p.id],
    );
    await repo.setFavorite(a.id, true);
    expect((await repo.list(const SfmFileQuery(favorite: true))).value.items.map((f) => f.id), [
      a.id,
    ]);
    await c.read(tagsRepositoryProvider).setFileTags(p.id, const [
      SfmTag(name: 'x', source: SfmTagSource.user),
    ]);
    expect((await repo.list(const SfmFileQuery(tag: 'x'))).value.items.map((f) => f.id), [p.id]);
    expect(
      const SfmFileQuery(mediaKind: SfmMediaKind.image, tag: 'x').cacheKey,
      'files:image:false:x:recent',
    );
    await repo.file(a.id);
    h.server.offline = true;
    final cached = await repo.list(const SfmFileQuery(favorite: true));
    expect((cached.offline, cached.value.items.single.contentUrl.host), (true, 'nas.local'));
    expect((await repo.file(a.id)).offline, isTrue);
  });

  test('versions, restoring one and the tag catalogue', () async {
    final a = h.server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('one'));
    h.server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('two'));
    final repo = c.read(filesRepositoryProvider);
    final versions = await repo.versions(a.id);
    expect(versions.map((v) => (v.versionNo, v.current)), [(2, true), (1, false)]);
    final restored = await repo.restoreVersion(a.id, versions.last.id);
    expect((restored.versionNo, restored.contentUrl.host), (3, 'nas.local'));
    final tags = c.read(tagsRepositoryProvider);
    expect((await tags.create('Aluguel')).name, 'Aluguel');
    await tags.create('reajuste');
    expect((await tags.list(prefix: 'al')).map((t) => (t.name, t.files)), [('Aluguel', 0)]);
    expect(tags.serverId, (await c.read(serverConnectionProvider.future)).current!.id);
  });

  test('missing thumbnails are asked again; at most 200 are kept', () async {
    final txt = h.server.seedFile(admin, admin.rootId, 'a.txt', [1]);
    final p = h.server.seedFile(admin, admin.rootId, 'p.png', [1], mime: 'image/png');
    final repo = c.read(filesRepositoryProvider);
    expect(await repo.thumbnail(txt.id), isNull);
    expect(await repo.thumbnail(txt.id), isNull);
    expect(h.server.count('GET', '/v1/files/${txt.id}/thumbnail'), 2);
    for (var i = 0; i < 200; i++) {
      await repo.thumbnail(p.id, versionId: 'v$i');
    }
    await repo.thumbnail(p.id, versionId: 'v0'); // kept, and now the most recently used
    await repo.thumbnail(p.id, versionId: 'v200'); // one too many: v1 goes, the least recent
    await repo.thumbnail(p.id, versionId: 'v0');
    expect(h.server.count('GET', '/v1/files/${p.id}/thumbnail'), 201);
    await repo.thumbnail(p.id, versionId: 'v1');
    expect(h.server.count('GET', '/v1/files/${p.id}/thumbnail'), 202);
  });

  test('previews say when they are whole and replace malformed bytes', () async {
    final a = h.server.seedFile(admin, admin.rootId, 'a.txt', [0x61, 0xC3, 0x28]);
    final repo = c.read(filesRepositoryProvider);
    final file = (await repo.file(a.id)).value;
    final preview = await repo.previewText(file);
    expect((preview.text, preview.truncated), ('a\uFFFD(', false));
    expect((await repo.previewText(file, maxBytes: 3)).truncated, isFalse); // exactly the file
  });

  test('a local copy reports progress, is made again when deleted and renews its URL', () async {
    final a = h.server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('hello'));
    final repo = c.read(filesRepositoryProvider);
    final file = (await repo.file(a.id)).value;
    final progress = <(int, int)>[];
    final path = await repo.localCopy(file, onProgress: (r, t) => progress.add((r, t)));
    expect(progress.last, (5, 5));
    File(path).deleteSync();
    h.server.advance(const Duration(hours: 7)); // the signed URL of file expired
    expect(File(await repo.localCopy(file)).readAsStringSync(), 'hello');
    expect(h.server.count('GET', '/v1/files/${a.id}'), 2);
  });

  test('without a current server the repositories refuse', () async {
    final id = (await c.read(serverConnectionProvider.future)).current!.id;
    await c.read(sessionControllerProvider.notifier).forgetServer(id);
    // Riverpod hands the provider's StateError over inside a ProviderException.
    final refused = throwsA(
      isA<ProviderException>().having((e) => e.exception, 'exception', isA<StateError>()),
    );
    expect(() => c.read(nodesRepositoryProvider), refused);
    expect(() => c.read(filesRepositoryProvider), refused);
    expect(() => c.read(tagsRepositoryProvider), refused);
  });

  test(
    'only the network falls back to the copy; children sort; the personal space is found',
    () async {
      final docs = h.server.seedFolder(admin, admin.rootId, 'Docs');
      final repo = c.read(nodesRepositoryProvider);
      await repo.node(docs.id);
      h.server.failNext('GET', '/v1/nodes/${docs.id}', FakeResponse.problem(404, 'node_not_found'));
      await expectLater(repo.node(docs.id), throwsA(isA<SfmApiException>()));
      h.server.seedFile(admin, admin.rootId, 'big.txt', [1, 2, 3]);
      h.server.seedFile(admin, admin.rootId, 'a.txt', [1]);
      final bySize = await repo.children(admin.rootId, sort: SfmNodeSort.size);
      expect(bySize.value.items.map((n) => n.name), ['Docs', 'big.txt', 'a.txt']);
      final serverId = (await c.read(serverConnectionProvider.future)).current!.id;
      expect(await h.cache.entry(serverId, 'children:${admin.rootId}:size'), isNotNull);
      Map<String, Object?> space(String id, String kind) => {
        'id': id,
        'kind': kind,
        'name': kind,
        'role': 'owner',
        'root_id': 'root-$id',
        'metadata_language': 'en',
      };
      h.server.failNext(
        'GET',
        '/v1/spaces',
        FakeResponse.json(200, {
          'items': [space('s2', 'shared'), space('s1', 'personal')],
          'next_cursor': null,
        }),
      );
      expect(await repo.personalRootId(), 'root-s1');
    },
  );

  test('a local copy continues a part left by an interrupted download', () async {
    final a = h.server.seedFile(admin, admin.rootId, 'a.txt', utf8.encode('hello'));
    final repo = c.read(filesRepositoryProvider);
    final file = (await repo.file(a.id)).value;
    final serverId = (await c.read(serverConnectionProvider.future)).current!.id;
    final target = await h.cache.downloadTarget(serverId, a.id, file.versionId, 'a.txt');
    File(target).writeAsStringSync('he');
    expect(File(await repo.localCopy(file)).readAsStringSync(), 'hello');
    final get = h.server.requests.lastWhere((r) => r.uri.path.endsWith('/content'));
    expect(get.header('range'), 'bytes=2-');
  });
}
