// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';
import 'package:integration_test/integration_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:path_provider/path_provider.dart';
import 'package:pdfrx/pdfrx.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_app/sfm_app.dart';
import 'package:sfm_core/platform.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_core/testing.dart';

import 'two_page_pdf.dart';

Future<void> _forgetEverything() async {
  final docs = await getApplicationDocumentsDirectory();
  for (final name in ['sfm.sqlite', 'sfm.sqlite-wal', 'sfm.sqlite-shm']) {
    final file = File('${docs.path}/$name');
    if (file.existsSync()) file.deleteSync();
  }
  await defaultSecureStorage.deleteAll();
}

Future<void> _until(WidgetTester tester, bool Function() condition) async {
  for (var i = 0; i < 300 && !condition(); i++) {
    await tester.pump(const Duration(milliseconds: 100));
  }
  expect(condition(), isTrue, reason: 'condition not met within 30 s');
}

/// On a device the keyboard takes part of the screen: the form scrolls the button into view first.
Future<void> _tapVisible(WidgetTester tester, Finder finder) async {
  await tester.ensureVisible(finder);
  await tester.pumpAndSettle();
  await tester.tap(finder);
}

Future<void> _menu(WidgetTester tester, String nodeId, String action) async {
  await tester.tap(find.byKey(Key('node.menu.$nodeId')));
  await tester.pumpAndSettle();
  await tester.tap(find.text(action).last);
  await tester.pumpAndSettle();
}

void main() {
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();

  testWidgets(
    'first run over plain HTTP: connect, set up, upload, preview, rename, favorite, trash, '
    'restore, sign out',
    (tester) async {
      final server = SfmFakeServer();
      final base = await server.serve(); // http://127.0.0.1:<port>, inside the emulator
      addTearDown(server.close);
      await _forgetEverything();
      final tmp = await getTemporaryDirectory();
      final notes = File('${tmp.path}/notes.txt')..writeAsStringSync('first line\nsecond line\n');
      final pdf = File('${tmp.path}/two-pages.pdf')..writeAsBytesSync(twoPagePdf());
      final services = FakePlatformServices()
        ..pickFilesResults.add([
          PickedFile(
            path: notes.path,
            name: 'notes.txt',
            size: notes.lengthSync(),
            modified: DateTime.utc(2023, 5, 1),
          ),
          PickedFile(
            path: pdf.path,
            name: 'two-pages.pdf',
            size: pdf.lengthSync(),
            modified: DateTime.utc(2023, 5, 2),
          ),
        ]);

      await runSfm(services);
      await tester.pumpAndSettle();

      await tester.tap(find.text('HTTP'));
      await tester.pumpAndSettle();
      expect(find.textContaining('without encryption'), findsOneWidget);
      await tester.enterText(find.byKey(const Key('connect.address')), '127.0.0.1:${base.port}');
      await _tapVisible(tester, find.byKey(const Key('connect.submit')));
      await tester.pumpAndSettle();

      await tester.enterText(find.byKey(const Key('setup.name')), 'Ana');
      await tester.enterText(find.byKey(const Key('setup.email')), 'ana@example.com');
      await tester.enterText(
        find.byKey(const Key('setup.password')),
        'correct horse battery staple',
      );
      await _tapVisible(tester, find.byKey(const Key('setup.submit')));
      await tester.pumpAndSettle();
      expect(find.text('Recent'), findsOneWidget);
      expect(find.text('Not encrypted'), findsOneWidget);

      await tester.tap(find.text('Files'));
      await tester.pumpAndSettle();
      await tester.tap(find.byTooltip('Upload files'));
      await tester.pumpAndSettle();
      final ana = server.accountByEmail('ana@example.com')!;
      await _until(
        tester,
        () =>
            server.nodeAt(ana, '/notes.txt') != null &&
            server.nodeAt(ana, '/two-pages.pdf') != null,
      );
      expect(server.nodeAt(ana, '/notes.txt')!.clientMTime, DateTime.utc(2023, 5, 1));
      final notesId = server.nodeAt(ana, '/notes.txt')!.id;
      final pdfId = server.nodeAt(ana, '/two-pages.pdf')!.id;

      await tester.pumpAndSettle();
      await tester.tap(find.text('notes.txt'));
      await tester.pumpAndSettle();
      expect(find.textContaining('first line'), findsOneWidget);
      await tester.tap(find.byKey(const Key('file.favorite')));
      await tester.pumpAndSettle();

      GoRouter.of(tester.element(find.byType(Scaffold).first)).go('/file/$pdfId?page=2');
      await tester.pumpAndSettle();
      expect(find.byType(PdfViewer), findsOneWidget);
      expect(tester.takeException(), isNull);

      GoRouter.of(tester.element(find.byType(Scaffold).first)).go('/browse/root');
      await tester.pumpAndSettle();
      await _menu(tester, notesId, 'Rename');
      await tester.enterText(find.byType(TextField).last, 'notes-2023.txt');
      await tester.tap(find.text('Save'));
      await tester.pumpAndSettle();
      expect(server.nodeAt(ana, '/notes-2023.txt'), isNotNull);

      await _menu(tester, notesId, 'Move to trash');
      expect(server.nodeAt(ana, '/notes-2023.txt'), isNull);
      GoRouter.of(tester.element(find.byType(Scaffold).first)).go('/trash');
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(Key('trash.restore.$notesId')));
      await tester.pumpAndSettle();
      expect(server.nodeAt(ana, '/notes-2023.txt'), isNotNull);

      await tester.tap(find.text('Settings'));
      await tester.pumpAndSettle();
      await tester.scrollUntilVisible(find.text('Sign out'), 200);
      await tester.tap(find.text('Sign out'));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('login.submit')), findsOneWidget);
    },
  );
}
