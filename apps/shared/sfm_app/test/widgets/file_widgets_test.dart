// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:io';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_app/src/widgets/file_icons.dart';
import 'package:sfm_app/src/widgets/thumbnail_image.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_core/testing.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../support/harness.dart';

void main() {
  test('icons follow the kind, or the MIME type before the server probed the file', () {
    IconData icon(String mime, [SfmMediaKind? kind]) =>
        iconForFile(isFolder: false, mediaKind: kind, mime: mime);
    expect(iconForFile(isFolder: true, mime: 'image/png'), Icons.folder_outlined);
    expect(icon('application/pdf'), Icons.picture_as_pdf_outlined);
    expect(icon('text/plain'), Icons.description_outlined);
    expect(icon('application/msword', SfmMediaKind.document), Icons.description_outlined);
    expect(icon('image/png'), Icons.photo_outlined);
    expect(icon('audio/mp4'), Icons.audiotrack_outlined);
    expect(icon('video/mp4'), Icons.movie_outlined);
    expect(icon('application/zip', SfmMediaKind.archive), Icons.folder_zip_outlined);
    expect(icon('text/x-go', SfmMediaKind.code), Icons.code);
    expect(icon('text/csv', SfmMediaKind.data), Icons.table_chart_outlined);
    expect(icon('application/octet-stream'), Icons.insert_drive_file_outlined);
    expect(icon('application/octet-stream', SfmMediaKind.other), Icons.insert_drive_file_outlined);
    expect(icon('application/octet-stream', SfmMediaKind.image), Icons.photo_outlined);
  });

  test('thumbnails of the same repository, file, version and size are the same image', () {
    FilesRepository repository() => FilesRepository(
      api: SfmApi(baseUrl: Uri.parse('http://nas.local'), tokens: MemoryTokenStore()),
      cache: MemoryLocalCache(downloadsDir: Directory.systemTemp),
      serverId: 's',
    );
    final repo = repository();
    final a = RepositoryThumbnail(repo, 'n', versionId: 'v');
    expect(a, RepositoryThumbnail(repo, 'n', versionId: 'v'));
    expect(a.hashCode, RepositoryThumbnail(repo, 'n', versionId: 'v').hashCode);
    expect(a, isNot(RepositoryThumbnail(repo, 'm', versionId: 'v')));
    expect(a, isNot(RepositoryThumbnail(repo, 'n', versionId: 'w')));
    expect(a, isNot(RepositoryThumbnail(repo, 'n', versionId: 'v', size: 1024)));
    expect(a, isNot(RepositoryThumbnail(repository(), 'n', versionId: 'v')));
  });

  testWidgets('images and videos ask the repository for a thumbnail; other files show the icon', (
    tester,
  ) async {
    final h = await AppHarness.create(tester);
    final repo = FilesRepository(api: h.api(), cache: h.cache, serverId: 'server-1');
    Widget thumb(String mime, {SfmMediaKind? kind, bool folder = false}) =>
        FileThumbnail(nodeId: 'n', versionId: 'v', mime: mime, mediaKind: kind, isFolder: folder);
    await tester.pumpWidget(
      ProviderScope(
        overrides: [filesRepositoryProvider.overrideWithValue(repo)],
        child: MaterialApp(
          home: Column(
            children: [
              thumb('image/png'),
              thumb('video/mp4'),
              thumb('application/pdf'),
              thumb('image/png', folder: true),
              thumb('application/octet-stream', kind: SfmMediaKind.image),
              thumb('image/png', kind: SfmMediaKind.document),
            ],
          ),
        ),
      ),
    );
    final images = [
      for (final t in tester.widgetList<SfmThumbnail>(find.byType(SfmThumbnail))) t.image,
    ];
    expect(images[0], RepositoryThumbnail(repo, 'n', versionId: 'v'));
    expect(images[1], RepositoryThumbnail(repo, 'n', versionId: 'v'));
    expect(images[2], isNull);
    expect(images[3], isNull);
    expect(images[4], RepositoryThumbnail(repo, 'n', versionId: 'v'));
    expect(images[5], isNull);
    // The server knows no file n: the requests end in errors and the icons stay.
    await tester.pump(const Duration(seconds: 1));
    expect(find.byIcon(Icons.photo_outlined), findsNWidgets(2));
    expect(find.byIcon(Icons.movie_outlined), findsOneWidget);
  });

  testWidgets('a thumbnail decodes from the repository; a file without one is an error', (
    tester,
  ) async {
    final h = await AppHarness.create(tester);
    final root = h.account!.rootId;
    final png = h.server.seedFile(
      h.account!,
      root,
      'a.png',
      onePixelPng,
      mime: 'image/png',
      mediaKind: 'image',
    );
    final txt = h.server.seedFile(h.account!, root, 'a.txt', [1]);
    final repo = FilesRepository(api: h.api(), cache: h.cache, serverId: 'server-1');
    Future<Object?> load(String id) => tester.runAsync(() {
      final done = Completer<Object>();
      RepositoryThumbnail(repo, id)
          .resolve(ImageConfiguration.empty)
          .addListener(
            ImageStreamListener(
              (image, _) => done.complete(image.image.width),
              onError: (error, _) => done.complete(error),
            ),
          );
      return done.future;
    });
    expect(await load(png.id), 1);
    expect(await load(txt.id), isA<StateError>());
  });
}
