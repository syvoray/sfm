// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:go_router/go_router.dart';
import 'package:integration_test/integration_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:path_provider/path_provider.dart';
import 'package:pdfrx/pdfrx.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_app/sfm_app.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/testing.dart';

import 'two_page_pdf.dart';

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

void _go(WidgetTester tester, String location) =>
    GoRouter.of(tester.element(find.byType(Scaffold).first)).go(location);

void main() {
  IntegrationTestWidgetsFlutterBinding.ensureInitialized();

  // A ProviderScope with SfmApp instead of runSfm: the recording goes through FakeVoiceRecorder,
  // since the emulator of the CI has no microphone (and the permission is P10's).
  testWidgets(
    'over plain HTTP: search to the page, a voice note transcribed by event, and Ask with a '
    'cited source',
    (tester) async {
      final server = SfmFakeServer()..features = ['files', 'ai', 'ingestion', 'search', 'ask'];
      final base = await server.serve(); // http://127.0.0.1:<port>, inside the emulator
      addTearDown(server.close);
      final dir = await Directory('${(await getTemporaryDirectory()).path}/sfm-ai-flow')
          .create(recursive: true);
      final tokens = <String, MemoryTokenStore>{};
      final recorder = FakeVoiceRecorder(length: const Duration(seconds: 3));
      await tester.pumpWidget(
        ProviderScope(
          overrides: [
            platformServicesProvider.overrideWithValue(FakePlatformServices()),
            localCacheProvider.overrideWithValue(MemoryLocalCache(downloadsDir: dir)),
            tokenStoreFactoryProvider.overrideWithValue(
              (id) => tokens.putIfAbsent(id, MemoryTokenStore.new),
            ),
            voiceRecorderFactoryProvider.overrideWithValue(() => recorder),
            voicePlayerFactoryProvider.overrideWithValue(FakeVoicePlayer.new),
            recordingsDirectoryProvider.overrideWith((ref) async => dir),
          ],
          child: const SfmApp(),
        ),
      );
      await tester.pumpAndSettle();

      await tester.tap(find.text('HTTP'));
      await tester.pumpAndSettle();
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

      final ana = server.accountByEmail('ana@example.com')!;
      server.bindAllRolesLocally(); // emits ai.status over the real event stream
      await _until(tester, () => find.text('AI: local · Local AI').evaluate().isNotEmpty);
      final pdf = server.seedFile(
        ana,
        ana.rootId,
        'contrato-aluguel.pdf',
        twoPagePdf(),
        mime: 'application/pdf',
      );
      server
        ..setChunks(pdf.id, const [
          FakeChunk(kind: 'content', text: 'Cláusula 5ª — Do reajuste anual pelo IGP-M', page: 2),
        ])
        ..inferredFilters = {
          'media_kinds': ['document'],
        }
        ..searchDegraded = [
          {'code': 'dense_incomplete', 'coverage': 0.62},
        ];

      // Search from home, then open the passage at its page.
      await tester.enterText(find.byType(TextField).first, 'reajuste');
      await tester.testTextInput.receiveAction(TextInputAction.search);
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('search.chip.mediaKind.document')), findsOneWidget);
      expect(
        find.text('Part of your files is not in the semantic index yet (62% done).'),
        findsOneWidget,
      );
      await _tapVisible(tester, find.text('p. 2'));
      await tester.pumpAndSettle();
      expect(find.byType(PdfViewer), findsOneWidget);

      // A voice note: recorded, sent, transcribing until note.updated arrives, then corrected.
      _go(tester, '/file/${pdf.id}?tab=notes');
      await tester.pumpAndSettle();
      await _tapVisible(tester, find.byKey(const Key('sfm.recorder.record')));
      await tester.pump(const Duration(seconds: 1));
      await _tapVisible(tester, find.byKey(const Key('sfm.recorder.stop')));
      await _until(tester, () => server.notesOf(pdf.id).isNotEmpty);
      await _until(tester, () => find.text('Transcribing…').evaluate().isNotEmpty);
      server.finishTranscription(
        server.notesOf(pdf.id).single.id,
        'renegociar o reajuste em março',
      );
      await _until(tester, () => find.text('renegociar o reajuste em março').evaluate().isNotEmpty);
      await _tapVisible(tester, find.byKey(const Key('sfm.transcript.edit')));
      await tester.pumpAndSettle();
      await tester.enterText(
        find.byKey(const Key('sfm.transcript.field')),
        'renegociar o reajuste em abril',
      );
      await _tapVisible(tester, find.text('Save'));
      await _until(
        tester,
        () => server.notesOf(pdf.id).single.text == 'renegociar o reajuste em abril',
      );

      // Ask: sources, the streamed answer, and the citation that opens the page.
      server.askScript = FakeAskScript(
        deltas: ['O reajuste segue ', 'o IGP-M [1].'],
        citations: [1],
      );
      // Each source is the best passage of a file: the question matches the clause on page 2
      // better than the corrected voice note, which a citation would open on the notes tab.
      _go(
        tester,
        Uri(path: '/ask', queryParameters: {'q': 'qual a cláusula do reajuste anual?'}).toString(),
      );
      await _until(tester, () => find.byKey(const Key('sfm.citation.1')).evaluate().isNotEmpty);
      expect(find.byKey(const Key('ask.source.1')), findsOneWidget);
      await _tapVisible(tester, find.byKey(const Key('sfm.citation.1')));
      await tester.pumpAndSettle();
      expect(find.byType(PdfViewer), findsOneWidget);
      expect(tester.takeException(), isNull);
    },
  );
}
