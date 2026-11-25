// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_app/src/ask/ask_screen.dart';
import 'package:sfm_app/src/l10n/sfm_localizations.dart';
import 'package:sfm_app/src/router.dart';
import 'package:sfm_app/src/screens/error_messages.dart';
import 'package:sfm_app/src/search/search_screen.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../support/harness.dart';

void main() {
  late AppHarness h;
  late FakeNode contract;

  Future<void> open(
    WidgetTester tester, {
    FakeAskScript? script,
    bool withFiles = true,
    String question = 'como é o reajuste?',
  }) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    if (withFiles) {
      contract = h.server.seedFile(h.account!, h.account!.rootId, 'contrato-aluguel.pdf', [
        1,
      ], mime: 'application/pdf');
      h.server.setChunks(contract.id, const [
        FakeChunk(kind: 'content', text: 'Cláusula 5ª — Do reajuste anual pelo IGP-M', page: 3),
      ]);
    }
    h.server.askScript = script;
    await h.pump(
      tester,
      location: Uri(path: '/ask', queryParameters: {'q': question}).toString(),
    );
  }

  String answerText(WidgetTester tester) => tester
      .widget<RichText>(
        find.descendant(of: find.byType(SfmStreamedText), matching: find.byType(RichText)).first,
      )
      .text
      .toPlainText();

  testWidgets('sources arrive first, then the streamed answer, then links for the cited sources', (
    tester,
  ) async {
    final hold = Completer<void>();
    await open(
      tester,
      script: FakeAskScript(
        deltas: ['O reajuste segue ', 'o IGP-M [1].'],
        citations: [1],
        hold: hold.future,
      ),
    );
    expect(find.byKey(const Key('ask.source.1')), findsOneWidget);
    expect(find.byKey(const Key('ask.cancel')), findsOneWidget);
    expect(find.byKey(const Key('sfm.citation.1')), findsNothing);
    hold.complete();
    await tester.pumpAndSettle();
    expect(answerText(tester), startsWith('O reajuste segue o IGP-M '));
    expect(find.byKey(const Key('sfm.citation.1')), findsOneWidget);
    expect(find.byKey(const Key('ask.submit')), findsOneWidget);
  });

  testWidgets('a citation opens the file at the cited page', (tester) async {
    await open(
      tester,
      script: FakeAskScript(deltas: ['Segue o IGP-M [1].'], citations: [1]),
    );
    await tester.tap(find.byKey(const Key('sfm.citation.1')));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/file/${contract.id}?tab=preview&page=3');
  });

  testWidgets('numbers that are not citations stay text', (tester) async {
    await open(
      tester,
      script: FakeAskScript(deltas: ['Veja [7] e [1].'], citations: [1]),
    );
    expect(find.byKey(const Key('sfm.citation.1')), findsOneWidget);
    expect(find.byKey(const Key('sfm.citation.7')), findsNothing);
    expect(answerText(tester), contains('[7]'));
  });

  testWidgets('with no sources the answer says the files do not answer', (tester) async {
    await open(tester, withFiles: false);
    expect(find.text('No passage in your files answers this question.'), findsOneWidget);
  });

  testWidgets('an error event keeps the text and says the answer is incomplete', (tester) async {
    await open(
      tester,
      script: FakeAskScript(deltas: ['O reajuste '], errorCode: 'chat_failed'),
    );
    expect(answerText(tester), 'O reajuste ');
    expect(
      find.text('The answer stopped before the end: The text model failed while answering.'),
      findsOneWidget,
    );
  });

  testWidgets('stop ends the answer and keeps the sources', (tester) async {
    await open(tester, script: FakeAskScript(hold: Completer<void>().future));
    await tester.tap(find.byKey(const Key('ask.cancel')));
    await tester.pumpAndSettle();
    expect(find.text('Stopped.'), findsOneWidget);
    expect(find.byKey(const Key('ask.source.1')), findsOneWidget);
  });

  testWidgets('problems before the stream are explained', (tester) async {
    await open(tester, script: FakeAskScript(problemStatus: 429, problemCode: 'ask_in_progress'));
    expect(find.text('Another question is still being answered. Wait a moment.'), findsOneWidget);
    h.server.askScript = FakeAskScript(problemStatus: 503, problemCode: 'chat_not_configured');
    await tester.tap(find.byKey(const Key('ask.submit')));
    await tester.pumpAndSettle();
    expect(find.text('Ask needs a text model. An administrator can set one up.'), findsOneWidget);
  });

  testWidgets('leaving the ask screen cancels the question', (tester) async {
    await open(tester, script: FakeAskScript(hold: Completer<void>().future));
    expect(h.server.openAskStreams, 1);
    tester.container().read(routerProvider).go('/home');
    await tester.pumpAndSettle();
    expect(h.server.openAskStreams, 0);
  });

  testWidgets('the degraded notices of the search show with the answer', (tester) async {
    await open(
      tester,
      script: FakeAskScript(
        deltas: ['Segue o IGP-M [1].'],
        citations: [1],
        degraded: [
          {'code': 'embed_unavailable'},
        ],
      ),
    );
    expect(
      find.text('Searching by words only: the semantic search model is unavailable.'),
      findsOneWidget,
    );
  });

  testWidgets('asking again from the field replaces the answer', (tester) async {
    await open(tester);
    await tester.enterText(find.byKey(const Key('ask.field')), 'qual é o valor do aluguel?');
    await tester.tap(find.byKey(const Key('ask.submit')));
    await tester.pumpAndSettle();
    expect(h.server.askRequests.map((r) => r['question']), [
      'como é o reajuste?',
      'qual é o valor do aluguel?',
    ]);
  });

  test('Ask problems have their own words; search problems the search screen\'s', () {
    final en = lookupSfmLocalizations(const Locale('en'));
    SfmApiException problem(String code) =>
        SfmApiException(SfmErrorKind.unavailable, status: 503, code: code);
    expect(
      [
        for (final code in [
          'ask_in_progress',
          'chat_not_configured',
          'chat_unavailable',
          'chat_context_too_small',
          'chat_failed',
          'chat_empty_answer',
          'question_too_long',
          'index_unavailable',
          'search_degraded',
        ])
          askProblemText(en, problem(code)),
      ],
      [
        'Another question is still being answered. Wait a moment.',
        'Ask needs a text model. An administrator can set one up.',
        'The text model is unavailable right now.',
        "The text model's context is too small to answer.",
        'The text model failed while answering.',
        'The text model gave an empty answer.',
        'The question is too long.',
        searchErrorText(en, problem('index_unavailable')),
        searchErrorText(en, problem('search_degraded')),
      ],
    );
    expect(askProblemText(en, problem('other')), messageForError(en, problem('other')));
  });

  testWidgets('a citation names its file and place, and a source opens the file there', (
    tester,
  ) async {
    await open(
      tester,
      script: FakeAskScript(deltas: ['Segue o IGP-M [1].'], citations: [1]),
    );
    expect(find.byTooltip('contrato-aluguel.pdf · p. 3'), findsOneWidget);
    expect(answerText(tester), isNot(endsWith('▍'))); // done: no caret
    final source = find.byKey(const Key('ask.source.1'));
    expect(
      [
        for (final text in ['[1]', 'contrato-aluguel.pdf', 'p. 3'])
          find.descendant(of: source, matching: find.text(text)).evaluate().length,
      ],
      [1, 1, 1],
    );
    await tester.tap(source);
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/file/${contract.id}?tab=preview&page=3');
  });

  testWidgets('an answer cut by an error says so once, without the problem banner', (tester) async {
    await open(
      tester,
      script: FakeAskScript(deltas: ['O reajuste '], errorCode: 'chat_failed'),
    );
    expect(find.text('The text model failed while answering.'), findsNothing);
    expect(find.byType(SfmBanner), findsNothing);
  });

  testWidgets('a blank question asks nothing, and a new q later does not ask again', (
    tester,
  ) async {
    await open(tester, question: '  ');
    expect(h.server.askRequests, isEmpty);
    await tester.enterText(find.byKey(const Key('ask.field')), 'como é o reajuste?');
    await tester.tap(find.byKey(const Key('ask.submit')));
    await tester.pumpAndSettle();
    tester.container().read(routerProvider).go('/ask?q=outra');
    await tester.pumpAndSettle();
    expect(h.server.askRequests.map((r) => r['question']), ['como é o reajuste?']);
  });

  testWidgets('while searching a still line says so', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    await h.pump(
      tester,
      location: '/ask',
      extra: [
        askControllerProvider.overrideWith(
          () => _Fixed(const AskState(phase: AskPhase.searching, question: 'q')),
        ),
      ],
    );
    expect(find.text('Looking for passages in your files…'), findsOneWidget);
    expect(find.byIcon(Icons.manage_search), findsOneWidget);
    expect(find.byKey(const Key('ask.cancel')), findsOneWidget);
    expect(find.byType(SfmStreamedText), findsNothing);
  });
}

/// An Ask controller held at one state, for the screen's look in each phase.
class _Fixed extends AskController {
  _Fixed(this.fixed);

  final AskState fixed;

  @override
  AskState build() => fixed;
}
