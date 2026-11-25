// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_app/src/l10n/sfm_localizations.dart';
import 'package:sfm_app/src/router.dart';
import 'package:sfm_app/src/screens/error_messages.dart';
import 'package:sfm_app/src/search/hit_tile.dart';
import 'package:sfm_app/src/search/search_controller.dart';
import 'package:sfm_app/src/search/search_screen.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../support/harness.dart';

/// The fake's answers, with name suggestions a second late, as a slow network may.
class _SlowSuggestions implements HttpClientAdapter {
  _SlowSuggestions(this._inner);

  final HttpClientAdapter _inner;

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    if (options.path.endsWith('/v1/suggest')) {
      await Future<void>.delayed(const Duration(seconds: 1));
    }
    return _inner.fetch(options, requestStream, cancelFuture);
  }

  @override
  void close({bool force = false}) => _inner.close(force: force);
}

void main() {
  late AppHarness h;
  late FakeNode contract;
  late FakeNode video;
  late FakeNode meeting;

  Future<void> open(
    WidgetTester tester,
    String query, {
    List<String> features = aiFeatures,
    void Function()? seed,
    Size size = const Size(390, 844),
  }) async {
    h = await AppHarness.create(tester, features: features);
    final root = h.account!.rootId;
    contract = h.server.seedFile(h.account!, root, 'contrato-aluguel.pdf', [
      1,
    ], mime: 'application/pdf');
    h.server.setChunks(contract.id, const [
      FakeChunk(kind: 'content', text: 'Cláusula 5ª — Do reajuste anual pelo IGP-M', page: 3),
    ]);
    video = h.server.seedFile(h.account!, root, 'vistoria.mp4', [0, 0, 0, 24], mime: 'video/mp4');
    h.server.setChunks(video.id, const [
      FakeChunk(
        kind: 'transcript',
        text: 'o reajuste anual será pelo IGP-M',
        startMs: 761000,
        endMs: 790000,
      ),
    ]);
    meeting = h.server.seedFile(h.account!, root, 'reuniao-12-11.m4a', [1], mime: 'audio/mp4');
    // Dio in a test body runs off the fake clock (P08 Task 15).
    await tester.runAsync(
      () => h.api().notes.addText(meeting.id, 'lembrar de renegociar o reajuste em março'),
    );
    seed?.call();
    await h.pump(
      tester,
      location: Uri(path: '/search', queryParameters: {'q': query}).toString(),
      size: size,
    );
  }

  testWidgets('on a phone Ask is an icon with its words as tooltip, so the field keeps the width', (
    tester,
  ) async {
    await open(tester, 'reajuste');
    final ask = find.byKey(const Key('search.ask'));
    expect(find.descendant(of: ask, matching: find.text('Ask your files')), findsNothing);
    expect(find.byTooltip('Ask your files'), findsOneWidget);
    expect(tester.getSize(find.byKey(const Key('search.field'))).width, greaterThan(280));
  });

  testWidgets('on a wide screen Ask shows its words', (tester) async {
    await open(tester, 'reajuste', size: const Size(1440, 900));
    expect(
      find.descendant(
        of: find.byKey(const Key('search.ask')),
        matching: find.text('Ask your files'),
      ),
      findsOneWidget,
    );
  });

  testWidgets('results show up to three matches with their kind and place', (tester) async {
    await open(tester, 'reajuste');
    expect(find.byType(HitTile), findsNWidgets(3));
    expect(find.text('p. 3'), findsOneWidget);
    expect(find.text('12:41'), findsOneWidget);
    expect(find.text('your note'), findsOneWidget);
    expect(find.textContaining('renegociar o reajuste'), findsOneWidget);
  });

  testWidgets('a page match opens the document at that page', (tester) async {
    await open(tester, 'reajuste');
    await tester.tap(find.text('p. 3'));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/file/${contract.id}?tab=preview&page=3');
  });

  testWidgets('a transcript match opens the player at its time', (tester) async {
    await open(tester, 'reajuste');
    await tester.tap(find.text('12:41'));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/file/${video.id}?tab=preview&t=761000');
  });

  testWidgets('inferred filters appear as chips marked as inferred', (tester) async {
    await open(
      tester,
      'reajuste no vídeo',
      seed: () => h.server.inferredFilters = {
        'media_kinds': ['video'],
      },
    );
    expect(find.byTooltip('Inferred from your search'), findsOneWidget);
    expect(find.byKey(const Key('search.chip.mediaKind.video')), findsOneWidget);
    expect(find.byType(HitTile), findsOneWidget);
  });

  testWidgets('removing an inferred filter searches again without understanding', (tester) async {
    await open(
      tester,
      'reajuste no vídeo',
      seed: () => h.server.inferredFilters = {
        'media_kinds': ['video'],
      },
    );
    await tester.tap(
      find.descendant(
        of: find.byKey(const Key('search.chip.mediaKind.video')),
        matching: find.byTooltip('Remove filter'),
      ),
    );
    await tester.pumpAndSettle();
    final last = h.server.searchRequests.last;
    expect(last['understand'], false);
    expect(last.containsKey('filters'), isFalse);
    expect(find.byKey(const Key('search.chip.mediaKind.video')), findsNothing);
    expect(find.byType(HitTile), findsNWidgets(3));
  });

  testWidgets('degraded notices are shown, dense_incomplete with its coverage', (tester) async {
    await open(
      tester,
      'reajuste',
      seed: () => h.server.searchDegraded = [
        {'code': 'dense_incomplete', 'coverage': 0.62},
        {'code': 'rerank_unavailable'},
      ],
    );
    expect(
      find.text('Part of your files is not in the semantic index yet (62% done).'),
      findsOneWidget,
    );
    expect(find.byKey(const Key('search.degraded.rerankUnavailable')), findsOneWidget);
  });

  testWidgets('more results load at the end of the list', (tester) async {
    await open(
      tester,
      'reajuste',
      seed: () {
        for (var i = 0; i < 22; i++) {
          final f = h.server.seedFile(
            h.account!,
            h.account!.rootId,
            'nota-${i.toString().padLeft(2, '0')}.txt',
            [1],
          );
          h.server.setChunks(f.id, const [FakeChunk(kind: 'content', text: 'reajuste')]);
        }
      },
    );
    expect(tester.container().read(searchControllerProvider).hits, hasLength(20));
    // The results' own scroll view: the search field scrolls its text too.
    await tester.scrollUntilVisible(
      find.byKey(const Key('search.more')),
      400,
      scrollable: find.descendant(
        of: find.byKey(const Key('search.results')),
        matching: find.byType(Scrollable),
      ),
    );
    await tester.tap(find.byKey(const Key('search.more')));
    await tester.pumpAndSettle();
    expect(tester.container().read(searchControllerProvider).hits, hasLength(25));
    expect(h.server.searchRequests.last['cursor'], '20');
  });

  testWidgets('name suggestions appear while typing and open the file', (tester) async {
    await open(tester, 'reajuste');
    await tester.enterText(find.byKey(const Key('search.field')), 'contr');
    await tester.pump(const Duration(milliseconds: 300));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(Key('search.suggestion.${contract.id}')));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/file/${contract.id}');
  });

  testWidgets('no results offers to ask instead', (tester) async {
    await open(tester, 'xyzzy');
    expect(find.text('No files match.'), findsOneWidget);
    await tester.tap(find.text('Ask your files').last);
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/ask?q=xyzzy');
  });

  testWidgets('search errors are explained', (tester) async {
    await open(
      tester,
      'reajuste',
      seed: () =>
          h.server.failNext('POST', '/v1/search', FakeResponse.problem(503, 'index_unavailable')),
    );
    expect(
      find.text('Search is unavailable right now: the index does not answer.'),
      findsOneWidget,
    );
  });

  testWidgets('without the ask feature there is no ask button', (tester) async {
    await open(tester, 'reajuste', features: const ['files', 'ai', 'ingestion', 'search']);
    expect(find.byKey(const Key('search.ask')), findsNothing);
  });

  test('chips name each kind of filter, and search errors have their own words', () {
    final en = lookupSfmLocalizations(const Locale('en'));
    const pets = [SfmTaxonomyCategory(key: 'pets', label: 'Pets')];
    final filters = SfmSearchFilters(
      folderId: 'f1',
      mediaKinds: SfmMediaKind.values,
      categories: const ['legal', 'pets'],
      tags: const ['aluguel'],
      mime: const ['application/pdf'],
      language: 'pt-BR',
      hasNotes: true,
      date: SfmDateRange(
        field: SfmDateField.updatedAt,
        from: DateTime.utc(2023),
        to: DateTime.utc(2023, 12, 31),
      ),
    );
    expect(
      [for (final v in filters.values) filterLabel(en, filters, v, pets, 'en')],
      [
        'In a folder',
        'Documents',
        'Photos',
        'Audio',
        'Video',
        'Archives',
        'Code',
        'Data',
        'Other',
        'Legal',
        'Pets',
        'aluguel',
        'application/pdf',
        'pt-BR',
        'With notes',
        'Jan 1, 2023 – Dec 31, 2023',
      ],
    );
    const date = SfmFilterValue(SfmFilterField.date);
    String day(DateTime? from, DateTime? to) => filterLabel(
      en,
      SfmSearchFilters(
        date: SfmDateRange(field: SfmDateField.createdAt, from: from, to: to),
      ),
      date,
      pets,
      'en',
    );
    expect(
      (day(DateTime.utc(2023), null), day(null, DateTime.utc(2023, 12, 31))),
      ('Since Jan 1, 2023', 'Until Dec 31, 2023'),
    );
    // A whole year, as "in 2023" is understood, says its year.
    expect(
      (
        day(DateTime.utc(2023), DateTime.utc(2023, 12, 31, 23, 59, 59)),
        day(DateTime.utc(2023, 1, 2), DateTime.utc(2023, 12, 31, 23, 59, 59)),
        day(DateTime.utc(2023), DateTime.utc(2024, 1, 1)),
      ),
      ('2023', 'Jan 2, 2023 – Dec 31, 2023', 'Jan 1, 2023 – Jan 1, 2024'),
    );
    SfmApiException problem(String code) =>
        SfmApiException(SfmErrorKind.unavailable, status: 503, code: code);
    expect(
      [
        for (final code in [
          'index_unavailable',
          'search_degraded',
          'search_unavailable',
          'filters_invalid',
        ])
          searchErrorText(en, problem(code)),
      ],
      [
        'Search is unavailable right now: the index does not answer.',
        'Search is unavailable: a search model is down and this server does not search in '
            'reduced mode.',
        'This server does not offer search.',
        'One of the filters is not valid.',
      ],
    );
    expect(searchErrorText(en, problem('other')), messageForError(en, problem('other')));
    expect(
      [for (final kind in SfmMatchKind.values) matchIcon(kind)],
      [
        Icons.badge_outlined,
        Icons.description_outlined,
        Icons.play_arrow,
        Icons.visibility_outlined,
        Icons.mic_none,
      ],
    );
  });

  testWidgets('once understanding is off, removing a filter of your own keeps it off', (
    tester,
  ) async {
    await open(
      tester,
      'reajuste no vídeo',
      seed: () => h.server.inferredFilters = {
        'media_kinds': ['video'],
        'categories': ['legal'],
        'tags': ['aluguel'],
      },
    );
    Finder remove(String chip) =>
        find.descendant(of: find.byKey(Key(chip)), matching: find.byTooltip('Remove filter'));
    SfmTone tone(String chip) => tester
        .widget<SfmChip>(find.descendant(of: find.byKey(Key(chip)), matching: find.byType(SfmChip)))
        .tone;
    expect(tone('search.chip.category.legal'), SfmTone.ai);
    await tester.tap(remove('search.chip.mediaKind.video'));
    await tester.pumpAndSettle();
    expect(h.server.searchRequests.last['filters'], {
      'categories': ['legal'],
      'tags': ['aluguel'],
    });
    expect(find.byTooltip('Inferred from your search'), findsNothing); // the rest is yours now
    expect(tone('search.chip.category.legal'), SfmTone.neutral);
    await tester.tap(remove('search.chip.category.legal'));
    await tester.pumpAndSettle();
    expect(h.server.searchRequests.last['understand'], false);
    expect(h.server.searchRequests.last['filters'], {
      'tags': ['aluguel'],
    });
  });

  testWidgets('suggestions wait for two letters and a pause, and submitting searches anew', (
    tester,
  ) async {
    await open(tester, 'reajuste');
    final suggests = h.server.count('GET', '/v1/suggest');
    await tester.enterText(find.byKey(const Key('search.field')), 'c');
    await tester.pump(const Duration(milliseconds: 300));
    expect(h.server.count('GET', '/v1/suggest'), suggests);
    await tester.enterText(find.byKey(const Key('search.field')), 'co');
    await tester.pump(const Duration(milliseconds: 100));
    await tester.enterText(find.byKey(const Key('search.field')), 'con');
    await tester.pump(const Duration(milliseconds: 300));
    await tester.pumpAndSettle();
    expect(h.server.count('GET', '/v1/suggest'), suggests + 1);
    expect(find.byKey(Key('search.suggestion.${contract.id}')), findsOneWidget);
    await tester.testTextInput.receiveAction(TextInputAction.search);
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/search?q=con');
    expect(h.server.searchRequests.last['query'], 'con');
    expect(find.byKey(Key('search.suggestion.${contract.id}')), findsNothing);
  });

  testWidgets('a note passage opens the note, the file row the file, and Ask takes the field', (
    tester,
  ) async {
    await open(tester, 'reajuste');
    final router = tester.container().read(routerProvider);
    await tester.tap(find.text('your note'));
    await tester.pumpAndSettle();
    final note = h.server.notesOf(meeting.id).single.id;
    expect(h.locationOf(tester), '/file/${meeting.id}?tab=notes&note=$note');
    router.go('/search?q=reajuste');
    await tester.pumpAndSettle();
    await tester.tap(find.text('vistoria.mp4'));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/file/${video.id}');
    router.go('/search?q=reajuste');
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('search.field')), 'quanto custa?');
    await tester.tap(find.byKey(const Key('search.ask')));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/ask?q=quanto+custa%3F');
  });

  testWidgets('a page that fails keeps the hits and says why', (tester) async {
    await open(
      tester,
      'reajuste',
      seed: () {
        for (var i = 0; i < 22; i++) {
          final f = h.server.seedFile(h.account!, h.account!.rootId, 'n$i.txt', [1]);
          h.server.setChunks(f.id, const [FakeChunk(kind: 'content', text: 'reajuste')]);
        }
      },
    );
    h.server.failNext('POST', '/v1/search', FakeResponse.problem(503, 'index_unavailable'));
    await tester.scrollUntilVisible(
      find.byKey(const Key('search.more')),
      400,
      scrollable: find.descendant(
        of: find.byKey(const Key('search.results')),
        matching: find.byType(Scrollable),
      ),
    );
    await tester.tap(find.byKey(const Key('search.more')));
    await tester.pumpAndSettle();
    expect(tester.container().read(searchControllerProvider).hits, hasLength(20));
    expect(
      find.text('Search is unavailable right now: the index does not answer.'),
      findsOneWidget,
    );
    expect(find.byType(HitTile), findsWidgets); // the hits stay in sight
  });

  testWidgets('without more pages there is no Show more; with no hits Ask is offered in place', (
    tester,
  ) async {
    await open(tester, 'reajuste');
    expect(find.byKey(const Key('search.more')), findsNothing);
    h.server.askScript = null;
    tester.container().read(routerProvider).go('/search?q=xyzzy');
    await tester.pumpAndSettle();
    expect(
      find.descendant(of: find.byType(SfmEmptyState), matching: find.text('Ask your files')),
      findsOneWidget,
    );
  });

  testWidgets('a blank query searches nothing', (tester) async {
    await open(tester, '   ');
    expect(h.server.searchRequests, isEmpty);
    expect(find.byType(HitTile), findsNothing);
  });

  testWidgets('suggestions for a text since changed are dropped', (tester) async {
    await open(tester, 'reajuste', seed: () => h.adapter = _SlowSuggestions(h.server.adapter()));
    await tester.enterText(find.byKey(const Key('search.field')), 'contr');
    await tester.pump(const Duration(milliseconds: 300)); // asked; the answer takes a second
    await tester.enterText(find.byKey(const Key('search.field')), 'zz');
    await tester.pump(const Duration(seconds: 1)); // the answer for "contr" arrives
    expect(find.byKey(Key('search.suggestion.${contract.id}')), findsNothing);
    await tester.pump(const Duration(seconds: 1));
    await tester.pumpAndSettle();
  });
}
