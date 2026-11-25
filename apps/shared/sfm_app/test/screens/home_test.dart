// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_app/extension_points.dart';
import 'package:sfm_app/src/formatting.dart';
import 'package:sfm_app/src/providers.dart';
import 'package:sfm_core/platform.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';

import '../support/harness.dart';

void main() {
  testWidgets('home lists recent files with the pipeline badge', (tester) async {
    final h = await AppHarness.create(tester);
    final root = h.account!.rootId;
    h.server.seedFile(
      h.account!,
      root,
      'reuniao.m4a',
      [1, 2, 3],
      mime: 'audio/mp4',
      pipeline: {
        'version_id': 'v',
        'status': 'processing',
        'stages': {
          'probe': {'state': 'running', 'updated_at': '2026-11-22T12:00:00Z'},
        },
      },
    );
    h.server.seedFile(
      h.account!,
      root,
      'contrato.pdf',
      [1],
      mime: 'application/pdf',
      pipeline: {'version_id': 'v', 'status': 'ready', 'stages': <String, Object?>{}},
    );
    await h.pump(tester);
    expect(find.text('reuniao.m4a'), findsOneWidget);
    expect(find.text('contrato.pdf'), findsOneWidget);
    expect(find.text('Analyzing'), findsOneWidget);
    await tester.tap(find.text('contrato.pdf'));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), startsWith('/file/'));
  });

  testWidgets('type shortcuts filter the list', (tester) async {
    final h = await AppHarness.create(tester);
    h.server.seedFile(h.account!, h.account!.rootId, 'foto.png', [1], mime: 'image/png');
    h.server.seedFile(h.account!, h.account!.rootId, 'doc.pdf', [1], mime: 'application/pdf');
    await h.pump(tester);
    await tester.tap(find.text('Photos'));
    await tester.pumpAndSettle();
    expect(find.text('foto.png'), findsOneWidget);
    expect(find.text('doc.pdf'), findsNothing);
    expect(h.locationOf(tester), '/home?kind=image');
  });

  testWidgets('submitting the search field calls the search handler', (tester) async {
    final h = await AppHarness.create(tester);
    final queries = <String>[];
    await h.pump(
      tester,
      extra: [searchSubmitHandlerProvider.overrideWithValue((context, q) => queries.add(q))],
    );
    await tester.enterText(find.byType(TextField).first, 'reajuste 2023');
    await tester.testTextInput.receiveAction(TextInputAction.search);
    await tester.pumpAndSettle();
    expect(queries, ['reajuste 2023']);
  });

  testWidgets('without a search feature the field explains it', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester);
    await tester.enterText(find.byType(TextField).first, 'reajuste');
    await tester.testTextInput.receiveAction(TextInputAction.search);
    await tester.pumpAndSettle();
    expect(
      find.text(
        'Searching needs the server\'s search feature, which this server does not offer yet.',
      ),
      findsOneWidget,
    );
  });

  testWidgets('uploading from home queues the picked files for the personal root', (tester) async {
    final h = await AppHarness.create(tester);
    h.platform.pickFilesResults.add([
      PickedFile(path: '${h.dir.path}/a.txt', name: 'a.txt', size: 3, modified: DateTime.utc(2023)),
    ]);
    await h.pump(tester);
    await tester.tap(find.byTooltip('Upload files'));
    await tester.pumpAndSettle();
    final transfer = tester.container().read(transferManagerProvider).current.single;
    expect((transfer.name, transfer.parentId), ('a.txt', h.account!.rootId));
    expect(find.text('1 upload started'), findsOneWidget);
  });

  testWidgets('favorites list favorite files and remove one', (tester) async {
    final h = await AppHarness.create(tester);
    final a = h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', [1]);
    await tester.runAsync(() async {
      final api = h.api(); // inside runAsync: Dio's Future(...) never fires on the fake clock
      await api.files.setFavorite(a.id, true);
      api.close();
    });
    await h.pump(tester, location: '/favorites');
    expect(find.text('a.txt'), findsOneWidget);
    await tester.tap(find.byKey(Key('favorite.${a.id}')));
    await tester.pumpAndSettle();
    expect(find.text('a.txt'), findsNothing);
    expect(find.text('Mark files as favorites to find them here.'), findsOneWidget);
  });

  testWidgets('a shortcut tapped again shows every kind', (tester) async {
    final h = await AppHarness.create(tester);
    h.server.seedFile(h.account!, h.account!.rootId, 'foto.png', [1], mime: 'image/png');
    h.server.seedFile(h.account!, h.account!.rootId, 'doc.pdf', [1], mime: 'application/pdf');
    await h.pump(tester, location: '/home?kind=image');
    expect(find.text('doc.pdf'), findsNothing);
    await tester.tap(find.text('Photos'));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/home');
    expect(find.text('doc.pdf'), findsOneWidget);
  });

  testWidgets('home without files says where uploads show up; a row shows size and date', (
    tester,
  ) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester);
    expect(find.text('Files you upload show up here.'), findsOneWidget);
    h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', [1, 2, 3]);
    tester.container().invalidate(filesListProvider(const SfmFileQuery()));
    await tester.pumpAndSettle();
    expect(find.text('Files you upload show up here.'), findsNothing);
    expect(find.text('3 B · ${formatDateTime(h.server.now, 'en')}'), findsOneWidget);
  });

  testWidgets('offline, home shows the saved list under the offline banner', (tester) async {
    final h = await AppHarness.create(tester);
    h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', [1]);
    await h.pump(tester);
    expect(find.text('Offline. Showing what was saved on this device.'), findsNothing);
    h.server.offline = true;
    tester.container().invalidate(filesListProvider(const SfmFileQuery()));
    await tester.pumpAndSettle();
    expect(find.text('a.txt'), findsOneWidget);
    expect(find.text('Offline. Showing what was saved on this device.'), findsOneWidget);
  });

  testWidgets('a list that cannot load offers to try again', (tester) async {
    final h = await AppHarness.create(tester);
    h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', [1]);
    h.server.failNext('GET', '/v1/files', FakeResponse.problem(403, 'forbidden'));
    await h.pump(tester);
    expect(find.text('Something went wrong.'), findsOneWidget);
    await tester.tap(find.text('Try again'));
    await tester.pumpAndSettle();
    expect(find.text('a.txt'), findsOneWidget);
  });

  testWidgets('cancelling the file picker uploads nothing', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester);
    await tester.tap(find.byTooltip('Upload files'));
    await tester.pumpAndSettle();
    expect(tester.container().read(transferManagerProvider).current, isEmpty);
    expect(find.byType(SnackBar), findsNothing);
  });

  testWidgets('a favorite opens its file', (tester) async {
    final h = await AppHarness.create(tester);
    final a = h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', [1]);
    await tester.runAsync(() async {
      final api = h.api();
      await api.files.setFavorite(a.id, true);
      api.close();
    });
    await h.pump(tester, location: '/favorites');
    await tester.tap(find.text('a.txt'));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/file/${a.id}');
  });

  testWidgets('pulling the list down asks the server again', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester);
    h.server.seedFile(h.account!, h.account!.rootId, 'novo.txt', [1]);
    await tester.fling(find.text('Recent'), const Offset(0, 400), 1000);
    await tester.pumpAndSettle();
    expect(find.text('novo.txt'), findsOneWidget);
  });

  testWidgets('an upload that cannot start says why', (tester) async {
    final h = await AppHarness.create(tester);
    h.platform.pickFilesResults.add([
      PickedFile(path: '${h.dir.path}/a.txt', name: 'a.txt', size: 3, modified: DateTime.utc(2023)),
    ]);
    h.server.failNext('GET', '/v1/spaces', FakeResponse.problem(403, 'forbidden'));
    await h.pump(tester);
    await tester.tap(find.byTooltip('Upload files'));
    await tester.pumpAndSettle();
    expect(find.text('Something went wrong.'), findsOneWidget);
    expect(tester.container().read(transferManagerProvider).current, isEmpty);
  });
}
