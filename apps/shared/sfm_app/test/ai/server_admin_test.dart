// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_app/src/ai/admin/queue_screen.dart';
import 'package:sfm_app/src/l10n/sfm_localizations.dart';
import 'package:sfm_app/src/router.dart';
import 'package:sfm_core/providers.dart';

import '../support/harness.dart';

Map<String, Object?> indexStatus({String state = 'ready', double coverage = 1, String? required}) =>
    {...fakeIndexReady, 'state': state, 'coverage': coverage, 'reindex_required': ?required};

void main() {
  late AppHarness h;
  Future<void> open(WidgetTester tester, String location, {bool live = false}) async {
    h.liveEvents = live;
    await h.pump(tester, location: location, size: const Size(1440, 1200));
  }

  testWidgets(
    'the queue shows counts per kind and parked reasons in words, and refreshes every 5 s',
    (tester) async {
      h = await AppHarness.create(tester, features: aiFeatures);
      h.server.queueStats = {
        'kinds': [
          {
            'kind': 'analyze',
            'queued': 2,
            'running': 1,
            'parked': 3,
            'failed': 0,
            'done': 7,
            'oldest_queued_seconds': 75.0,
          },
        ],
        'parked': [
          {'reason': 'model:vision', 'jobs': 3},
        ],
        'oldest_queued_seconds': 75.0,
      };
      await open(tester, '/admin/queue');
      final analyze = find.byKey(const Key('queue.kind.analyze'));
      expect(find.descendant(of: analyze, matching: find.text('Analysis')), findsOneWidget);
      expect(
        find.descendant(
          of: analyze,
          matching: find.text('2 waiting · 1 running · 3 on hold · 0 failed · 7 done'),
        ),
        findsOneWidget,
      );
      expect(find.text('Oldest waiting job: 1:15'), findsOneWidget);
      final parked = find.byKey(const Key('queue.parked.model:vision'));
      expect(
        find.descendant(of: parked, matching: find.text('Waiting for the vision model')),
        findsOneWidget,
      );
      expect(find.descendant(of: parked, matching: find.text('3 jobs')), findsOneWidget);
      await tester.pump(const Duration(seconds: 5));
      await tester.pumpAndSettle();
      expect(h.server.count('GET', '/v1/admin/queue'), 2);
    },
  );

  testWidgets('the index shows state, coverage and targets, and a rebuild confirms the estimate', (
    tester,
  ) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    h.server.indexStatus = indexStatus(state: 'backfilling', coverage: 0.62);
    await open(tester, '/admin/index');
    expect(find.text('Filling in vectors'), findsOneWidget);
    expect(find.text('Semantic coverage: 62%'), findsOneWidget);
    await tester.tap(
      find.descendant(
        of: find.byKey(const Key('index.quantization')),
        matching: find.text('Binary (smaller, less precise)'),
      ),
    );
    await tester.pump();
    await tester.tap(find.byKey(const Key('index.reindex')));
    await tester.pumpAndSettle();
    expect(find.text('Confirm the work this starts'), findsOneWidget);
    expect(find.text('4,000 tokens'), findsOneWidget);
    await tester.tap(find.text('Start'));
    await tester.pumpAndSettle();
    expect(h.server.requests.lastWhere((r) => r.uri.path == '/v1/admin/index/reindex').json(), {
      'quantization': 'binary',
    });
    expect(find.text('Rebuild requested. It starts within seconds.'), findsOneWidget);
    expect(find.text('Rebuilding'), findsOneWidget);
  });

  testWidgets('a rebuild started elsewhere in the meantime is refused with the reason', (
    tester,
  ) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    await open(tester, '/admin/index');
    h.server.indexStatus = indexStatus(state: 'reindexing', coverage: 0.1);
    await tester.tap(find.byKey(const Key('index.reindex')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Start'));
    await tester.pumpAndSettle();
    expect(find.text('A rebuild is already running.'), findsOneWidget);
    expect(
      h.server.requests.lastWhere((r) => r.uri.path == '/v1/admin/index/reindex').json(),
      {'quantization': 'scalar'}, // the one chosen at first
    );
  });

  testWidgets('index.progress events move the coverage, and the reason to rebuild is explained', (
    tester,
  ) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    h.server.indexStatus = indexStatus(required: 'canary_mismatch');
    await open(tester, '/admin/index', live: true);
    expect(
      find.textContaining('answers differently from when the index was built'),
      findsOneWidget,
    );
    h.server.emit('index.progress', {
      'state': 'reindexing',
      'coverage': 0.25,
      'done': 25,
      'total': 100,
    });
    await tester.pump(const Duration(milliseconds: 50));
    await tester.pumpAndSettle();
    expect(find.text('Semantic coverage: 25%'), findsOneWidget);
    expect(find.text('Rebuilding'), findsOneWidget);
  });

  testWidgets('categories are edited, added, moved, removed and saved', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    await open(tester, '/admin/taxonomy');
    await tester.enterText(find.byKey(const Key('taxonomy.row.0.label')), 'Money');
    await tester.tap(find.byKey(const Key('taxonomy.add')));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('taxonomy.row.13.key')), 'pets');
    await tester.enterText(find.byKey(const Key('taxonomy.row.13.label')), 'Pets');
    await tester.ensureVisible(find.byKey(const Key('taxonomy.row.13.up')));
    await tester.tap(find.byKey(const Key('taxonomy.row.13.up')));
    await tester.pumpAndSettle();
    await tester.ensureVisible(find.byKey(const Key('taxonomy.row.13.remove')));
    await tester.tap(find.byKey(const Key('taxonomy.row.13.remove'))); // "other", now last
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('taxonomy.save')));
    await tester.pumpAndSettle();
    expect(find.text('Categories saved.'), findsOneWidget);
    final keys = h.server.taxonomy.map((c) => c['key']).toList();
    expect(keys.first, 'finance');
    expect(keys.sublist(keys.length - 2), ['reference', 'pets']);
    expect(keys, isNot(contains('other')));
    expect(h.server.taxonomy.first['label'], 'Money');
  });

  testWidgets('an invalid taxonomy is explained and never sent', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    await open(tester, '/admin/taxonomy');
    await tester.tap(find.byKey(const Key('taxonomy.add')));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('taxonomy.row.13.key')), 'finance');
    await tester.enterText(find.byKey(const Key('taxonomy.row.13.label')), 'Again');
    await tester.tap(find.byKey(const Key('taxonomy.save')));
    await tester.pumpAndSettle();
    expect(find.textContaining('Each key must be unique'), findsOneWidget);
    expect(h.server.count('PUT', '/v1/admin/taxonomy'), 0);
  });

  testWidgets(
    'reanalyzing files from the categories fetches the estimate and asks before queueing',
    (tester) async {
      h = await AppHarness.create(tester, features: aiFeatures);
      await open(tester, '/admin/taxonomy');
      await tester.ensureVisible(find.byKey(const Key('taxonomy.reanalyze')));
      await tester.tap(find.byKey(const Key('taxonomy.reanalyze')));
      await tester.pumpAndSettle();
      expect(find.text('No file matches: there is nothing to reanalyze.'), findsOneWidget);
      h.server.seedFile(h.account!, h.account!.rootId, 'contrato.pdf', [
        1,
      ], mime: 'application/pdf');
      h.server.seedFile(h.account!, h.account!.rootId, 'foto.jpg', [1], mime: 'image/jpeg');
      await tester.tap(find.byKey(const Key('taxonomy.reanalyze')));
      await tester.pumpAndSettle();
      expect(find.text('Reanalyze 2 files?'), findsOneWidget);
      expect(find.text('2 calls to the text model, about 4,000 input tokens.'), findsOneWidget);
      expect(find.textContaining('The text model is external'), findsNothing);
      await tester.tap(find.byKey(const Key('reanalyze.accept')));
      await tester.pumpAndSettle();
      expect(
        h.server.requests
            .where((r) => r.uri.path == '/v1/admin/reanalyze')
            .map((r) => r.json())
            .toList(),
        [
          {'dry_run': true},
          {'dry_run': true},
          {'dry_run': false},
        ],
      );
      expect(h.server.reanalyzed, hasLength(2));
      expect(find.text('Reanalysis queued for 2 files.'), findsOneWidget);
    },
  );

  test('job kinds have their words, and an unknown one shows as it is', () {
    final en = lookupSfmLocalizations(const Locale('en'));
    expect(
      [
        for (final kind in [
          'probe',
          'import',
          'extract_text',
          'transcribe',
          'describe',
          'analyze',
          'chunk',
          'note_transcribe',
          'index_backfill',
          'reindex',
          'teleport',
        ])
          jobKindText(en, kind),
      ],
      [
        'File check',
        'Import',
        'Text extraction',
        'Transcription',
        'Image and video description',
        'Analysis',
        'Passages',
        'Voice note transcription',
        'Index vectors',
        'Reindex',
        'teleport',
      ],
    );
  });

  testWidgets('an empty queue says so, and leaving stops the refresh', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    h.server.queueStats = {
      'kinds': <Object?>[],
      'parked': <Object?>[],
      'oldest_queued_seconds': 0.0,
    };
    await open(tester, '/admin/queue');
    expect(find.text('The queue is empty.'), findsOneWidget);
    tester.container().read(routerProvider).go('/admin/users');
    await tester.pumpAndSettle();
    await tester.pump(const Duration(seconds: 6));
    expect(h.server.count('GET', '/v1/admin/queue'), 1); // a clock left running would ask again
  });

  testWidgets('the index names its targets, the other states and reasons, and holds Rebuild '
      'while one runs', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    h.server.indexStatus = {
      ...indexStatus(state: 'unavailable', required: 'embed_model_changed'),
      'targets': [
        {
          ...(fakeIndexReady['targets']! as List).single as Map<String, Object?>,
          'state': 'building',
          'embed_model': null,
          'dense_points': 4,
          'cursor_lag': 3,
        },
      ],
    };
    await open(tester, '/admin/index');
    for (final text in [
      'Unavailable',
      'The embedding model changed: rebuild the index to use it.',
      'building · words only · 1024 dimensions · scalar',
      '4 of 10 with vectors · 3 changes behind',
    ]) {
      expect(find.text(text), findsOneWidget, reason: text);
    }
    h.server.indexStatus = indexStatus(state: 'reindexing', required: 'collections_missing');
    tester.container().read(routerProvider).go('/admin/queue');
    await tester.pumpAndSettle();
    tester.container().read(routerProvider).go('/admin/index');
    await tester.pumpAndSettle();
    expect(find.textContaining('The index is missing from Qdrant'), findsOneWidget);
    expect(tester.widget<FilledButton>(find.byKey(const Key('index.reindex'))).onPressed, isNull);
  });

  testWidgets('an index.progress that says ready reads the status again', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    h.server.indexStatus = indexStatus(state: 'reindexing', coverage: 0.5);
    await open(tester, '/admin/index', live: true);
    final reads = h.server.count('GET', '/v1/admin/index');
    h.server.indexStatus = indexStatus();
    h.server.emit('index.progress', {'state': 'ready', 'coverage': 1.0, 'done': 100, 'total': 100});
    await tester.pump(const Duration(milliseconds: 50));
    await tester.pumpAndSettle();
    expect(h.server.count('GET', '/v1/admin/index'), reads + 1);
    expect(find.text('Ready'), findsWidgets);
  });

  testWidgets('categories: translated keys say so, old keys stay, the first cannot go up, and '
      'bad ones are refused', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    await open(tester, '/admin/taxonomy');
    expect(find.text('Shown as Finance in this app'), findsOneWidget);
    expect(tester.widget<TextField>(find.byKey(const Key('taxonomy.row.0.key'))).readOnly, isTrue);
    expect(tester.widget<IconButton>(find.byKey(const Key('taxonomy.row.0.up'))).onPressed, isNull);
    Future<void> saveExpectingRefusal() async {
      // The last notice goes away first: it would cover Save.
      await tester.pump(const Duration(seconds: 5));
      await tester.pumpAndSettle();
      expect(find.textContaining('Each key must be unique'), findsNothing);
      await tester.tap(find.byKey(const Key('taxonomy.save')));
      await tester.pumpAndSettle();
      expect(find.textContaining('Each key must be unique'), findsOneWidget);
      expect(h.server.count('PUT', '/v1/admin/taxonomy'), 0);
    }

    await tester.tap(find.byKey(const Key('taxonomy.add')));
    await tester.pumpAndSettle();
    expect(
      tester.widget<TextField>(find.byKey(const Key('taxonomy.row.13.key'))).readOnly,
      isFalse,
    );
    await tester.enterText(find.byKey(const Key('taxonomy.row.13.key')), 'Pets');
    await tester.enterText(find.byKey(const Key('taxonomy.row.13.label')), 'Pets');
    await saveExpectingRefusal(); // an upper case key
    await tester.enterText(find.byKey(const Key('taxonomy.row.13.key')), 'pets');
    await tester.enterText(find.byKey(const Key('taxonomy.row.13.label')), ' ');
    await saveExpectingRefusal(); // no label
    for (var n = 13; n >= 0; n--) {
      await tester.ensureVisible(find.byKey(Key('taxonomy.row.$n.remove')));
      await tester.tap(find.byKey(Key('taxonomy.row.$n.remove')));
      await tester.pump();
    }
    await saveExpectingRefusal(); // no category at all
  });

  testWidgets('a taxonomy the server refuses gets the same words', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    await open(tester, '/admin/taxonomy');
    h.server.failNext('PUT', '/v1/admin/taxonomy', FakeResponse.problem(422, 'invalid_taxonomy'));
    await tester.tap(find.byKey(const Key('taxonomy.save')));
    await tester.pumpAndSettle();
    expect(find.textContaining('Each key must be unique'), findsOneWidget);
  });

  testWidgets('jobs on hold with nothing else queued are not an empty queue', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    h.server.queueStats = {
      'kinds': <Object?>[],
      'parked': [
        {'reason': 'nomodel:asr', 'jobs': 2},
      ],
      'oldest_queued_seconds': 0.0,
    };
    await open(tester, '/admin/queue');
    expect(find.text('The queue is empty.'), findsNothing);
    expect(find.text('No speech model set up'), findsOneWidget);
  });

  testWidgets('saved categories reach the app at once', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    await open(tester, '/admin/taxonomy');
    final container = tester.container();
    container.listen(taxonomyProvider, (_, _) {});
    await tester.pumpAndSettle(); // the categories load in the test's clock
    expect(container.read(taxonomyProvider).value!.map((c) => c.key), isNot(contains('pets')));
    await tester.tap(find.byKey(const Key('taxonomy.add')));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('taxonomy.row.13.key')), 'pets');
    await tester.enterText(find.byKey(const Key('taxonomy.row.13.label')), 'Pets');
    await tester.tap(find.byKey(const Key('taxonomy.save')));
    await tester.pumpAndSettle();
    expect(container.read(taxonomyProvider).value!.map((c) => c.key), contains('pets'));
  });
}
