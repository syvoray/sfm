// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_app/extension_points.dart';
import 'package:sfm_app/src/ai/admin_sections_bar.dart';
import 'package:sfm_app/src/ai/insights_tab.dart';
import 'package:sfm_app/src/ask/ask_screen.dart';
import 'package:sfm_app/src/notes/notes_tab.dart';
import 'package:sfm_app/src/router.dart';
import 'package:sfm_app/src/search/search_screen.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../support/harness.dart';

Map<String, Object?> unboundStatus() => {
  'roles': [
    for (final r in ['chat', 'vision', 'asr', 'embed', 'rerank'])
      {
        'role': r,
        'bound': false,
        'available': false,
        'provider': '',
        'model': '',
        'reason': 'not_configured',
      },
  ],
  'query_understanding': false,
};

void main() {
  testWidgets('every user sees where the AI runs, and the sheet lists each role', (tester) async {
    final h = await AppHarness.create(tester, admin: false, features: aiFeatures);
    h.server.bindAllRolesLocally();
    await h.pump(tester);
    expect(find.text('AI: local · Local AI'), findsOneWidget);
    await tester.tap(find.text('AI: local · Local AI'));
    await tester.pumpAndSettle();
    for (final title in [
      'Analysis and answers',
      'Images and video',
      'Speech to text',
      'Semantic search',
      'Result ranking',
    ]) {
      expect(find.text(title), findsOneWidget);
    }
    expect(find.text('Local AI · fake-chat'), findsNWidgets(2)); // chat and vision
    expect(find.text('Manage AI'), findsNothing); // not an admin
  });

  testWidgets('an ai.status event changes the badge at once', (tester) async {
    final h = await AppHarness.create(tester, features: aiFeatures);
    h.liveEvents = true;
    h.server.bindAllRolesLocally();
    await h.pump(tester);
    expect(find.text('AI: local · Local AI'), findsOneWidget);
    h.server.emit('ai.status', unboundStatus());
    await tester.pump();
    await tester.pumpAndSettle();
    expect(find.text('AI: off'), findsOneWidget);
  });

  testWidgets('without the ai feature there is no origin badge', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester);
    expect(find.byType(SfmAiOriginBadge), findsNothing);
  });

  testWidgets('with every feature the extension points carry the P09 entries', (tester) async {
    final h = await AppHarness.create(tester, features: aiFeatures);
    await h.pump(tester);
    final c = tester.container();
    expect(c.read(fileDetailTabsProvider).map((t) => t.id), [
      'preview',
      'insights',
      'notes',
      'details',
      'versions',
    ]);
    expect(c.read(adminSectionsProvider).map((s) => s.route), [
      '/admin/users',
      '/admin/ai',
      '/admin/usage',
      '/admin/queue',
      '/admin/index',
      '/admin/taxonomy',
    ]);
    expect(c.read(fileBadgeBuildersProvider), hasLength(3));
    expect(c.read(shellStatusBuildersProvider), hasLength(3));
  });

  testWidgets('searching from home opens the search screen', (tester) async {
    final h = await AppHarness.create(tester, features: aiFeatures);
    await h.pump(tester);
    await tester.enterText(find.byType(TextField).first, 'reajuste 2023');
    await tester.testTextInput.receiveAction(TextInputAction.search);
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/search?q=reajuste+2023');
  });

  testWidgets('the folder browser shows category, notes and state from the listing alone', (
    tester,
  ) async {
    final h = await AppHarness.create(tester, features: aiFeatures);
    final a = h.server.seedFile(
      h.account!,
      h.account!.rootId,
      'contrato.pdf',
      [1],
      mime: 'application/pdf',
      pipeline: {
        'version_id': 'v',
        'status': 'processing',
        'stages': {
          'analyze': {'state': 'running', 'updated_at': '2026-11-22T12:00:00Z'},
        },
      },
    );
    h.server.setAnalysis(a.id, {
      'version_id': 'v',
      'title': 'Contrato',
      'summary': '',
      'category': 'legal',
      'doc_type': '',
      'language': 'pt-BR',
      'entities': {
        'people': <Object?>[],
        'organizations': <Object?>[],
        'places': <Object?>[],
        'products': <Object?>[],
      },
      'key_dates': <Object?>[],
      'amounts': <Object?>[],
      'sensitivity': 'none',
      'suggested_name': '',
      'confidence': 0.9,
      'model': 'fake-chat',
      'user_fields': <Object?>[],
      'updated_at': '2026-11-22T12:00:00Z',
    });
    // Dio in a test body runs off the fake clock (P08 Task 15).
    await tester.runAsync(() => h.api().notes.addText(a.id, 'ver a cláusula 4'));
    await h.pump(tester, location: '/browse/root');
    expect(find.text('Legal'), findsOneWidget);
    expect(find.text('1 note'), findsOneWidget);
    expect(find.text('Analyzing'), findsOneWidget);
    expect(h.server.count('GET', '/v1/files/${a.id}'), 0);
  });

  testWidgets('a waiting stage names the model, and a ready file shows no state in lists', (
    tester,
  ) async {
    final h = await AppHarness.create(tester, features: aiFeatures);
    h.server.seedFile(
      h.account!,
      h.account!.rootId,
      'foto.jpg',
      [1],
      mime: 'image/jpeg',
      pipeline: {
        'version_id': 'v',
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
    h.server.seedFile(
      h.account!,
      h.account!.rootId,
      'notas.txt',
      [1],
      pipeline: {'version_id': 'v', 'status': 'ready', 'stages': <String, Object?>{}},
    );
    await h.pump(tester);
    expect(find.text('Waiting for the vision model'), findsOneWidget);
    expect(find.text('Ready'), findsNothing);
  });

  testWidgets(
    'the admin sections bar moves between admin pages, and users who are not admins never '
    'get there',
    (tester) async {
      final h = await AppHarness.create(tester, features: aiFeatures);
      await h.pump(tester, location: '/admin/users', size: const Size(1440, 900));
      await tester.tap(
        find.descendant(of: find.byType(AdminSectionsBar), matching: find.text('AI')),
      );
      await tester.pumpAndSettle();
      expect(h.locationOf(tester), '/admin/ai');
      final user = await AppHarness.create(tester, admin: false, features: aiFeatures);
      await user.pump(tester, location: '/admin/ai');
      expect(user.locationOf(tester), '/home');
    },
  );

  testWidgets('the sheet says where each role runs and why one is unavailable, and leads admins '
      'to Manage AI', (tester) async {
    final h = await AppHarness.create(tester, features: aiFeatures);
    h.liveEvents = true;
    await h.pump(tester);
    h.server.emit('ai.status', {
      'roles': [
        {
          'role': 'chat',
          'bound': true,
          'available': true,
          'locality': 'external',
          'provider': 'OpenRouter',
          'model': 'gpt-x',
        },
        {
          'role': 'vision',
          'bound': true,
          'available': false,
          'locality': 'local',
          'provider': 'vLLM',
          'model': 'qwen-vl',
          'reason': 'connection_down',
        },
        for (final r in ['asr', 'embed', 'rerank'])
          {
            'role': r,
            'bound': false,
            'available': false,
            'provider': '',
            'model': '',
            'reason': 'not_configured',
          },
      ],
      'query_understanding': false,
    });
    await tester.pump();
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('sfm.aiOrigin.attention')), findsOneWidget);
    expect(
      tester.widget<SfmAiOriginBadge>(find.byType(SfmAiOriginBadge)).origin,
      SfmAiOrigin.mixed,
    );
    await tester.tap(find.text('AI: local and external'));
    await tester.pumpAndSettle();
    expect(find.byType(BottomSheet), findsOneWidget);
    expect(
      [
        for (final text in [
          'OpenRouter · gpt-x',
          'vLLM · qwen-vl',
          'External',
          'Local',
          'Available',
          'Provider unreachable',
          'Not set up',
          'Searches are sent to the text model so it can understand them.',
        ])
          find.text(text).evaluate().length,
      ],
      [1, 1, 1, 1, 1, 1, 3, 0],
    );
    SfmTone tone(String label) =>
        tester.widget<SfmStatusBadge>(find.widgetWithText(SfmStatusBadge, label).first).tone;
    expect(
      [
        for (final label in [
          'External',
          'Local',
          'Available',
          'Provider unreachable',
          'Not set up',
        ])
          tone(label),
      ],
      [SfmTone.warning, SfmTone.success, SfmTone.success, SfmTone.danger, SfmTone.neutral],
    );
    expect(find.text(' · '), findsNothing); // no provider line for a role that is not bound
    await tester.ensureVisible(find.text('Manage AI'));
    await tester.tap(find.text('Manage AI'));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/admin/ai');
    expect(find.byType(BottomSheet), findsNothing);
  });

  testWidgets('on a wide screen the status opens in a dialog', (tester) async {
    final h = await AppHarness.create(tester, admin: false, features: aiFeatures);
    h.server.bindAllRolesLocally();
    await h.pump(tester, size: const Size(1440, 900));
    await tester.tap(find.byType(SfmAiOriginBadge));
    await tester.pumpAndSettle();
    expect(find.byType(Dialog), findsOneWidget);
    expect(find.text('Images and video'), findsOneWidget);
    // Chat is local, so searches go to it to be understood.
    expect(
      find.text('Searches are sent to the text model so it can understand them.'),
      findsOneWidget,
    );
    expect(
      tester.widget<SfmAiOriginBadge>(find.byType(SfmAiOriginBadge)).origin,
      SfmAiOrigin.local,
    );
    expect(find.byTooltip('Where the AI runs'), findsOneWidget);
  });

  testWidgets('each server feature brings its own entries', (tester) async {
    for (final (features, sections, tabs, badges) in [
      (
        ['files', 'ai'],
        ['/admin/users', '/admin/ai', '/admin/usage', '/admin/queue'],
        ['preview', 'details', 'versions'],
        1,
      ),
      (
        ['files', 'search'],
        ['/admin/users', '/admin/queue', '/admin/index'],
        ['preview', 'details', 'versions'],
        1,
      ),
      (
        ['files', 'ingestion'],
        ['/admin/users', '/admin/queue', '/admin/taxonomy'],
        ['preview', 'insights', 'notes', 'details', 'versions'],
        3,
      ),
    ]) {
      final h = await AppHarness.create(tester, features: features);
      await h.pump(tester);
      final c = tester.container();
      expect(c.read(adminSectionsProvider).map((s) => s.route), sections, reason: '$features');
      expect(c.read(fileDetailTabsProvider).map((t) => t.id), tabs, reason: '$features');
      expect(c.read(fileBadgeBuildersProvider), hasLength(badges), reason: '$features');
      expect(
        c.read(shellStatusBuildersProvider),
        hasLength(features.contains('ai') ? 3 : 2),
        reason: '$features',
      );
      c.read(searchSubmitHandlerProvider)(tester.element(find.byType(NavigationBar)), 'x');
      await tester.pumpAndSettle();
      expect(
        (h.locationOf(tester), find.text('Search is not available').evaluate().length),
        features.contains('search') ? ('/search?q=x', 0) : ('/home', 1),
        reason: '$features',
      );
    }
  });

  testWidgets('the AI routes open their screens, and a file opens on its insights or notes tab', (
    tester,
  ) async {
    final h = await AppHarness.create(tester, features: aiFeatures);
    final a = h.server.seedFile(h.account!, h.account!.rootId, 'a.pdf', [
      1,
    ], mime: 'application/pdf');
    await h.pump(tester, size: const Size(1440, 900));
    final router = tester.container().read(routerProvider);
    Future<void> go(String location) async {
      router.go(location);
      await tester.pumpAndSettle();
    }

    await go('/search?q=reajuste');
    expect(tester.widget<SearchScreen>(find.byType(SearchScreen)).query, 'reajuste');
    await go('/ask?q=quando+vence');
    expect(tester.widget<AskScreen>(find.byType(AskScreen)).question, 'quando vence');
    for (final (location, title) in [
      ('/search', 'Search'),
      ('/ask', 'Ask'),
      ('/admin/ai', 'AI'),
      ('/admin/ai/setup', 'Set up AI'),
      ('/admin/usage', 'Usage and budgets'),
      ('/admin/queue', 'Queue'),
      ('/admin/index', 'Search index'),
      ('/admin/taxonomy', 'Categories'),
    ]) {
      await go(location);
      expect(find.widgetWithText(AppBar, title), findsOneWidget, reason: location);
    }
    SfmChip chip(String label) => tester.widget<SfmChip>(
      find.descendant(
        of: find.byType(AdminSectionsBar),
        matching: find.widgetWithText(SfmChip, label),
      ),
    );
    expect((chip('Categories').selected, chip('Categories').onPressed), (true, null));
    expect((chip('Queue').selected, chip('Queue').onPressed == null), (false, false));
    await go('/file/${a.id}?tab=insights');
    expect(find.byType(InsightsTab), findsOneWidget);
    await go('/file/${a.id}?tab=notes');
    expect(find.byType(NotesTab), findsOneWidget);
  });
}
