// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_app/src/ai/insights_tab.dart';
import 'package:sfm_app/src/ai/similar_files.dart';
import 'package:sfm_app/src/providers.dart';
import 'package:sfm_app/src/screens/file/tag_editor.dart';

import '../support/harness.dart';

Map<String, Object?> analysis({String suggestedName = '', String category = 'legal'}) => {
  'version_id': 'v1',
  'title': 'Contrato de locação',
  'summary': 'Aluguel do apartamento da praia.',
  'category': category,
  'doc_type': 'contrato',
  'language': 'pt-BR',
  'entities': {
    'people': ['Ana Souza'],
    'organizations': <Object?>[],
    'places': ['Santos'],
    'products': <Object?>[],
  },
  'key_dates': <Object?>[],
  'amounts': <Object?>[],
  'sensitivity': 'personal',
  'suggested_name': suggestedName,
  'confidence': 0.92,
  'model': 'fake-chat',
  'user_fields': <Object?>[],
  'updated_at': '2026-11-22T10:06:00Z',
};

Map<String, Object?> ready() => {
  'version_id': 'v1',
  'status': 'ready',
  'stages': <String, Object?>{},
};

void main() {
  late AppHarness h;
  Future<FakeNode> open(
    WidgetTester tester, {
    String name = 'contrato.pdf',
    String mime = 'application/pdf',
    Map<String, Object?>? withAnalysis,
    Map<String, Object?>? pipeline,
  }) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    final a = h.server.seedFile(
      h.account!,
      h.account!.rootId,
      name,
      [1],
      mime: mime,
      pipeline: pipeline ?? ready(),
    );
    if (withAnalysis != null) h.server.setAnalysis(a.id, withAnalysis);
    await h.pump(tester, location: '/file/${a.id}?tab=insights', size: const Size(1440, 900));
    return a;
  }

  Finder inTab(Finder finder) => find.descendant(of: find.byType(InsightsTab), matching: finder);

  testWidgets('insights show the state, summary, category, type and entities', (tester) async {
    await open(tester, withAnalysis: analysis());
    expect(inTab(find.text('Ready')), findsOneWidget);
    expect(inTab(find.text('Aluguel do apartamento da praia.')), findsOneWidget);
    expect(inTab(find.text('Legal')), findsOneWidget);
    expect(inTab(find.text('contrato')), findsOneWidget);
    expect(inTab(find.text('Ana Souza')), findsOneWidget);
    expect(inTab(find.text('Personal')), findsOneWidget);
    expect(inTab(find.text('Analyzed by fake-chat')), findsOneWidget);
  });

  testWidgets('correcting the title sends it and marks it as edited by you', (tester) async {
    final a = await open(tester, withAnalysis: analysis());
    await tester.tap(find.byKey(const Key('insights.title.edit')));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('insights.title.field')), 'Meu contrato');
    await tester.tap(inTab(find.text('Save')));
    await tester.pumpAndSettle();
    expect(inTab(find.text('Meu contrato')), findsOneWidget);
    expect(inTab(find.text('Edited by you')), findsOneWidget);
    final corrected = (await tester.runAsync(() => h.api().files.file(a.id)))!;
    expect(corrected.analysis!.userFields.map((f) => f.toString()), ['title']);
  });

  testWidgets('choosing a category sends the taxonomy key', (tester) async {
    final a = await open(tester, withAnalysis: analysis());
    await tester.tap(find.byKey(const Key('insights.category')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Home').last);
    await tester.pumpAndSettle();
    expect((await tester.runAsync(() => h.api().files.file(a.id)))!.category, 'home');
  });

  testWidgets('accepting the suggested name renames the file and the suggestion goes away', (
    tester,
  ) async {
    final a = await open(
      tester,
      name: 'IMG_2034.jpg',
      mime: 'image/jpeg',
      withAnalysis: analysis(suggestedName: 'praia-santos-2024.jpg'),
    );
    expect(find.text('praia-santos-2024.jpg'), findsOneWidget);
    await tester.tap(find.byKey(const Key('insights.suggested.accept')));
    await tester.pumpAndSettle();
    expect(h.server.nodeAt(h.account!, '/praia-santos-2024.jpg')!.id, a.id);
    expect(find.byKey(const Key('insights.suggested')), findsNothing);
    expect(find.text('IMG_2034.jpg'), findsNothing); // the folder beside it has the new name too
  });

  testWidgets('keeping the current name dismisses the suggestion for good', (tester) async {
    final a = await open(
      tester,
      name: 'IMG_2034.jpg',
      mime: 'image/jpeg',
      withAnalysis: analysis(suggestedName: 'praia-santos-2024.jpg'),
    );
    await tester.tap(find.byKey(const Key('insights.suggested.dismiss')));
    await tester.pumpAndSettle();
    expect(h.server.nodeAt(h.account!, '/IMG_2034.jpg')!.id, a.id);
    expect(find.byKey(const Key('insights.suggested')), findsNothing);
    final dismissed = (await tester.runAsync(() => h.api().files.file(a.id)))!;
    expect(dismissed.analysis!.userFields.map((f) => f.toString()), ['suggested_name']);
  });

  testWidgets('the tags of the file show with the AI mark', (tester) async {
    final a = await open(tester, withAnalysis: analysis());
    // Only the pipeline makes AI tags: a client's PUT keeps the AI tags it lists (P02a), as
    // P08's tests seed them.
    h.server.setAiTags(a.id, ['reajuste']);
    tester.container().invalidate(fileProvider(a.id));
    await tester.pumpAndSettle();
    expect(inTab(find.byType(TagEditor)), findsOneWidget);
    expect(inTab(find.byTooltip('Applied by the AI')), findsOneWidget);
  });

  testWidgets('the state names the model it waits for, and analyzing again asks the server', (
    tester,
  ) async {
    final a = await open(
      tester,
      withAnalysis: analysis(),
      pipeline: {
        'version_id': 'v1',
        'status': 'partial',
        'stages': {
          'describe': {
            'state': 'waiting_model',
            'reason': 'model:vision',
            'updated_at': '2026-11-22T12:00:00Z',
          },
        },
      },
    );
    expect(inTab(find.text('Waiting for the vision model')), findsOneWidget);
    await tester.tap(find.byKey(const Key('insights.reanalyze')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Analyze again').last);
    await tester.pumpAndSettle();
    expect(h.server.reanalyzed, ['${a.id}:analysis']);
    expect(find.text('Analysis requested.'), findsOneWidget);
  });

  testWidgets('processing everything again asks first', (tester) async {
    final a = await open(tester, withAnalysis: analysis());
    for (final answer in ['Cancel', 'Continue']) {
      await tester.tap(find.byKey(const Key('insights.reanalyze')));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Process everything again').last);
      await tester.pumpAndSettle();
      expect(find.textContaining('using the AI again'), findsOneWidget);
      await tester.tap(find.text(answer).last);
      await tester.pumpAndSettle();
    }
    expect(h.server.reanalyzed, ['${a.id}:all']);
  });

  testWidgets('a transcript segment opens the player at its time', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    final a = h.server.seedFile(
      h.account!,
      h.account!.rootId,
      'reuniao.m4a',
      [1],
      mime: 'audio/mp4',
      pipeline: ready(),
    );
    h.server.setAnalysis(a.id, analysis(category: 'work'));
    h.server.setTranscript(a.id, [(0, 12306, 'bom dia'), (761000, 790000, 'o reajuste anual')]);
    await h.pump(tester, location: '/file/${a.id}?tab=insights', size: const Size(1440, 900));
    expect(inTab(find.text('12:41')), findsOneWidget);
    await tester.tap(find.byKey(const Key('insights.transcript.1')));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/file/${a.id}?tab=preview&t=761000');
  });

  testWidgets('extracted text pages open the document at their page', (tester) async {
    final a = await open(tester, withAnalysis: analysis());
    h.server.setExtractedText(a.id, ['Página um', 'Cláusula 5ª — Do reajuste']);
    await tester.tap(find.byKey(const Key('insights.showText')));
    await tester.pumpAndSettle();
    expect(inTab(find.text('Cláusula 5ª — Do reajuste')), findsOneWidget);
    await tester.tap(find.byKey(const Key('insights.page.2')));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/file/${a.id}?tab=preview&page=2');
  });

  testWidgets('similar files are listed and open', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    final a = h.server.seedFile(
      h.account!,
      h.account!.rootId,
      'contrato.pdf',
      [1],
      mime: 'application/pdf',
      pipeline: ready(),
    );
    final v = h.server.seedFile(h.account!, h.account!.rootId, 'vistoria.mp4', [
      0,
      0,
      0,
      24,
    ], mime: 'video/mp4');
    h.server
      ..setAnalysis(a.id, analysis())
      ..similarFiles[a.id] = [v.id];
    await h.pump(tester, location: '/file/${a.id}?tab=insights', size: const Size(1440, 900));
    // The tab's own scroll view: the screen has others (the folder beside it, the tabs).
    await tester.scrollUntilVisible(
      find.byKey(Key('similar.${v.id}')),
      200,
      scrollable: inTab(find.byType(Scrollable)).first,
    );
    await tester.tap(find.byKey(Key('similar.${v.id}')));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/file/${v.id}');
  });

  testWidgets('a file that was never analyzed says so, with its state', (tester) async {
    await open(
      tester,
      pipeline: {
        'version_id': 'v1',
        'status': 'partial',
        'stages': {
          'analyze': {
            'state': 'no_model',
            'reason': 'nomodel:chat',
            'updated_at': '2026-11-22T12:00:00Z',
          },
        },
      },
    );
    expect(inTab(find.text('This file has not been analyzed yet.')), findsOneWidget);
    expect(inTab(find.text('No text model set up')), findsOneWidget);
  });

  testWidgets('a refused correction says why and keeps the field; cancel leaves the value', (
    tester,
  ) async {
    final a = await open(tester, withAnalysis: analysis());
    h.server.failNext(
      'PATCH',
      '/v1/files/${a.id}/analysis',
      FakeResponse.problem(503, 'unavailable'),
    );
    await tester.tap(find.byKey(const Key('insights.title.edit')));
    await tester.pumpAndSettle();
    final field = tester.widget<TextField>(find.byKey(const Key('insights.title.field')));
    expect((field.controller!.text, field.maxLines), ('Contrato de locação', 1));
    await tester.enterText(find.byKey(const Key('insights.title.field')), 'Meu contrato');
    await tester.tap(inTab(find.text('Save')));
    await tester.pumpAndSettle();
    expect(find.byType(SnackBar), findsOneWidget);
    expect(find.byKey(const Key('insights.title.field')), findsOneWidget);
    await tester.enterText(find.byKey(const Key('insights.title.field')), '   ');
    await tester.pump();
    expect(tester.widget<FilledButton>(inTab(find.byType(FilledButton))).onPressed, isNull);
    await tester.tap(inTab(find.text('Cancel')));
    await tester.pumpAndSettle();
    expect(inTab(find.text('Contrato de locação')), findsOneWidget);
    expect(inTab(find.text('Edited by you')), findsNothing);
  });

  testWidgets('the same category sends nothing, and one the server no longer has is explained', (
    tester,
  ) async {
    final a = await open(tester, withAnalysis: analysis());
    await tester.tap(find.byKey(const Key('insights.category')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Legal').last);
    await tester.pumpAndSettle();
    expect(h.server.count('PATCH', '/v1/files/${a.id}/analysis'), 0);
    h.server.failNext(
      'PATCH',
      '/v1/files/${a.id}/analysis',
      FakeResponse.problem(422, 'unknown_category'),
    );
    await tester.tap(find.byKey(const Key('insights.category')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Home').last);
    await tester.pumpAndSettle();
    expect(find.text('This category no longer exists.'), findsOneWidget);
  });

  testWidgets('corrections stop at the length the server keeps, and a longer one says so', (
    tester,
  ) async {
    final a = await open(tester, withAnalysis: analysis());
    for (final (field, max) in [('title', 200), ('summary', 4000), ('doc_type', 80)]) {
      await tester.tap(find.byKey(Key('insights.$field.edit')));
      await tester.pumpAndSettle();
      expect(
        tester.widget<TextField>(find.byKey(Key('insights.$field.field'))).maxLength,
        max,
        reason: field,
      );
    }
    // The server counts otherwise than the field (an emoji made of several code points).
    h.server.failNext(
      'PATCH',
      '/v1/files/${a.id}/analysis',
      FakeResponse.problem(422, 'field_too_long'),
    );
    await tester.enterText(find.byKey(const Key('insights.title.field')), 'Contrato 👨‍👩‍👧');
    await tester.tap(inTab(find.text('Save')).first);
    await tester.pumpAndSettle();
    expect(find.text('Too long to keep: shorten it and save again.'), findsOneWidget);
  });

  testWidgets('what the analysis did not find is left out; dates and amounts follow the locale', (
    tester,
  ) async {
    await open(
      tester,
      withAnalysis: {
        ...analysis(),
        'sensitivity': 'none',
        'key_dates': [
          {'date': '2024-03-12', 'label': 'vencimento'},
        ],
        'amounts': [
          {'value': 1800.5, 'currency': 'BRL', 'label': 'aluguel'},
        ],
      },
    );
    for (final (text, count) in [
      ('Sensitive content', 0),
      ('Organizations', 0),
      ('Products', 0),
      ('People', 1),
      ('Places', 1),
      ('Mar 12, 2024 · vencimento', 1),
      (r'R$1,800.50 · aluguel', 1),
    ]) {
      expect(inTab(find.text(text)), findsNWidgets(count), reason: text);
    }
    await tester.tap(find.byKey(const Key('insights.summary.edit')));
    await tester.pumpAndSettle();
    expect(tester.widget<TextField>(find.byKey(const Key('insights.summary.field'))).maxLines, 8);
  });

  testWidgets('a category the taxonomy no longer lists still shows; no dates or amounts, no '
      'headings for them', (tester) async {
    await open(tester, withAnalysis: analysis(category: 'pets'));
    expect(inTab(find.text('pets')), findsOneWidget);
    expect(inTab(find.text('Dates')), findsNothing);
    expect(inTab(find.text('Amounts')), findsNothing);
  });

  testWidgets('on a phone the tab is one column, and a suggestion equal to the name is no news', (
    tester,
  ) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    final a = h.server.seedFile(
      h.account!,
      h.account!.rootId,
      'contrato.pdf',
      [1],
      mime: 'application/pdf',
      pipeline: ready(),
    );
    h.server.setAnalysis(a.id, analysis(suggestedName: 'contrato.pdf'));
    await h.pump(tester, location: '/file/${a.id}?tab=insights');
    expect(find.byKey(const Key('insights.suggested')), findsNothing);
    final title = tester.getTopLeft(find.byKey(const Key('insights.title')));
    final tags = tester.getTopLeft(inTab(find.text('Tags')));
    expect((tags.dy > title.dy, tags.dx), (true, title.dx));
    await h.pump(tester, location: '/file/${a.id}?tab=insights', size: const Size(1440, 900));
    final (wideTitle, wideTags) = (
      tester.getTopLeft(find.byKey(const Key('insights.title'))),
      tester.getTopLeft(inTab(find.text('Tags'))),
    );
    expect((wideTags.dx > wideTitle.dx, wideTags.dy < wideTitle.dy), (true, true));
  });

  testWidgets('a scanned page says the vision model describes it, and a cut text says so', (
    tester,
  ) async {
    final a = await open(tester, withAnalysis: analysis());
    h.server.setExtractedText(a.id, ['', 'Cláusula 6ª'], truncated: true, needsVision: {1});
    await tester.tap(find.byKey(const Key('insights.showText')));
    await tester.pumpAndSettle();
    expect(inTab(find.text('Page without text: the vision model describes it.')), findsOneWidget);
    expect(inTab(find.text('The text was cut at the extraction limit.')), findsOneWidget);
    expect(inTab(find.text('Page 1')), findsOneWidget);
    expect(inTab(find.text('Cláusula 6ª')), findsOneWidget); // page 2 has its text
  });

  testWidgets('audio has no extracted text, documents no transcript, and without search there '
      'are no similar files', (tester) async {
    h = await AppHarness.create(tester, features: ['files', 'ai', 'ingestion']);
    final doc = h.server.seedFile(
      h.account!,
      h.account!.rootId,
      'contrato.pdf',
      [1],
      mime: 'application/pdf',
      pipeline: ready(),
    );
    final audio = h.server.seedFile(
      h.account!,
      h.account!.rootId,
      'reuniao.m4a',
      [1],
      mime: 'audio/mp4',
      pipeline: ready(),
    );
    h.server
      ..setAnalysis(doc.id, analysis())
      ..setTranscript(doc.id, [(0, 1000, 'não deve aparecer')])
      ..setAnalysis(audio.id, analysis());
    await h.pump(tester, location: '/file/${doc.id}?tab=insights', size: const Size(1440, 900));
    expect(find.byKey(const Key('insights.showText')), findsOneWidget);
    expect(inTab(find.text('Transcript')), findsNothing);
    expect(find.byType(SimilarFiles), findsNothing);
    await h.pump(tester, location: '/file/${audio.id}?tab=insights', size: const Size(1440, 900));
    expect(find.byKey(const Key('insights.showText')), findsNothing);
  });

  testWidgets('no similar files says so, and a refused reanalysis says why', (tester) async {
    final a = await open(tester, withAnalysis: analysis());
    await tester.scrollUntilVisible(
      inTab(find.text('No similar files yet.')),
      200,
      scrollable: inTab(find.byType(Scrollable)).first,
    );
    h.server.failNext(
      'POST',
      '/v1/files/${a.id}/reanalyze',
      FakeResponse.problem(503, 'unavailable'),
    );
    await tester.tap(find.byKey(const Key('insights.reanalyze')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Analyze again').last);
    await tester.pumpAndSettle();
    expect(find.byType(SnackBar), findsOneWidget);
    expect(find.text('Analysis requested.'), findsNothing);
  });
}
