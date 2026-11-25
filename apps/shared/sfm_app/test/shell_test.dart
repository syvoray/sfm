// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_app/extension_points.dart';
import 'package:sfm_app/sfm_app.dart';
import 'package:sfm_app/src/router.dart';
import 'package:sfm_app/src/widgets/file_badges.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import 'support/harness.dart';

/// The palette's field (the home screen has a search field of its own).
final paletteField = find.descendant(of: find.byType(Dialog), matching: find.byType(TextField));

void main() {
  testWidgets('a phone shows four destinations at the bottom', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester);
    final bar = find.byType(NavigationBar);
    expect(bar, findsOneWidget);
    for (final label in ['Home', 'Files', 'Transfers', 'Settings']) {
      expect(find.descendant(of: bar, matching: find.text(label)), findsOneWidget);
    }
    expect(find.descendant(of: bar, matching: find.text('Trash')), findsNothing);
  });

  testWidgets('a desktop sidebar adds favorites, trash and, for admins, admin', (tester) async {
    for (final (admin, expectAdmin) in [(true, findsOneWidget), (false, findsNothing)]) {
      final h = await AppHarness.create(tester, admin: admin);
      await h.pump(tester, size: const Size(1440, 900));
      final sidebar = find.byKey(const Key('sfm.sidebar'));
      for (final label in ['Home', 'Files', 'Favorites', 'Trash', 'Transfers', 'Settings']) {
        expect(find.descendant(of: sidebar, matching: find.text(label)), findsOneWidget);
      }
      expect(find.descendant(of: sidebar, matching: find.text('Admin')), expectAdmin);
    }
  });

  testWidgets('the shell shows the not-encrypted indicator for http servers', (tester) async {
    final http = await AppHarness.create(tester);
    await http.pump(tester);
    expect(find.text('Not encrypted'), findsOneWidget);
    final https = await AppHarness.create(tester, baseUrl: 'https://files.example.com');
    await https.pump(tester);
    expect(find.text('Not encrypted'), findsNothing);
  });

  testWidgets('Ctrl+K opens the command palette', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester, size: const Size(1440, 900));
    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.keyK);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await tester.pumpAndSettle();
    expect(find.text('Type a command'), findsOneWidget);
    await tester.enterText(paletteField, 'trash');
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/trash');
  });

  group('the keyboard still works after going back to a destination already open', () {
    const desktop = Size(1440, 900);
    Future<void> side(WidgetTester tester, String label) async {
      await tester.tap(
        find.descendant(of: find.byKey(const Key('sfm.sidebar')), matching: find.text(label)),
      );
      await tester.pumpAndSettle();
    }

    Future<void> ctrl(WidgetTester tester, LogicalKeyboardKey key) async {
      await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
      await tester.sendKeyEvent(key);
      await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
      await tester.pumpAndSettle();
    }

    testWidgets('Ctrl+K', (tester) async {
      final h = await AppHarness.create(tester);
      await h.pump(tester, size: desktop);
      await side(tester, 'Favorites');
      await side(tester, 'Home');
      await ctrl(tester, LogicalKeyboardKey.keyK);
      expect(find.text('Type a command'), findsOneWidget);
    });

    testWidgets("the browser's Ctrl+A", (tester) async {
      final h = await AppHarness.create(tester);
      final docs = h.server.seedFolder(h.account!, h.account!.rootId, 'Docs');
      for (final name in ['a.txt', 'b.txt', 'c.txt']) {
        h.server.seedFile(h.account!, docs.id, name, [1]);
      }
      await h.pump(tester, location: '/browse/${docs.id}', size: desktop);
      await side(tester, 'Home');
      await side(tester, 'Files');
      expect(h.locationOf(tester), '/browse/${docs.id}');
      await ctrl(tester, LogicalKeyboardKey.keyA);
      expect(find.text('3 selected'), findsOneWidget);
      await ctrl(tester, LogicalKeyboardKey.keyK); // and the shell's, from inside the browser
      expect(find.text('Type a command'), findsOneWidget);
    });
  });

  testWidgets('the P08 extension points have their defaults', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester);
    final c = tester.container();
    expect(c.read(fileDetailTabsProvider).map((t) => t.id), ['preview', 'details', 'versions']);
    expect(c.read(adminSectionsProvider).map((s) => s.route), ['/admin/users', '/admin/queue']);
    expect(c.read(fileBadgeBuildersProvider), hasLength(1));
    expect(c.read(shellStatusBuildersProvider), hasLength(2));
    c.read(searchSubmitHandlerProvider)(tester.element(find.byType(NavigationBar)), 'reajuste');
    await tester.pumpAndSettle();
    expect(find.text('Search is not available'), findsOneWidget);
  });

  testWidgets('the pipeline badge shows processing and partial, nothing when ready', (
    tester,
  ) async {
    SfmFile withStatus(SfmPipelineStatus? s) => SfmFile(
      id: 'f',
      spaceId: 's',
      parentId: 'p',
      name: 'a',
      path: '/a',
      size: 1,
      mime: 'text/plain',
      sha256: 'x',
      versionId: 'v',
      versionNo: 1,
      createdAt: DateTime.utc(2026),
      updatedAt: DateTime.utc(2026),
      favorite: false,
      tags: const [],
      contentUrl: Uri.parse('http://x/c'),
      pipeline: s == null ? null : SfmPipeline(versionId: 'v', status: s, stages: const {}),
    );
    await tester.pumpWidget(
      MaterialApp(
        localizationsDelegates: [
          SfmLocalizations.delegate,
          ...GlobalMaterialLocalizations.delegates,
        ],
        home: Builder(
          builder: (context) => Column(
            children: [
              for (final s in [
                SfmPipelineStatus.processing,
                SfmPipelineStatus.partial,
                SfmPipelineStatus.ready,
                null,
              ])
                pipelineBadge(context, withStatus(s)) ?? const Text('none'),
            ],
          ),
        ),
      ),
    );
    expect(find.text('Analyzing'), findsOneWidget);
    expect(find.text('Partly processed'), findsOneWidget);
    expect(find.text('none'), findsNWidgets(2));
    expect(find.byType(CircularProgressIndicator), findsNothing);
    // Which status gives which badge.
    Widget? badgeFor(SfmPipelineStatus? s) =>
        pipelineBadge(tester.element(find.byType(Column)), withStatus(s));
    expect(badgeFor(SfmPipelineStatus.ready), isNull);
    expect(badgeFor(null), isNull);
    expect(
      badgeFor(SfmPipelineStatus.processing),
      isA<SfmStatusBadge>()
          .having((b) => b.label, 'label', 'Analyzing')
          .having((b) => b.tone, 'tone', SfmTone.info)
          .having((b) => b.icon, 'icon', Icons.hourglass_top)
          .having((b) => b.busy, 'busy', false),
    );
    expect(
      badgeFor(SfmPipelineStatus.partial),
      isA<SfmStatusBadge>()
          .having((b) => b.label, 'label', 'Partly processed')
          .having((b) => b.tone, 'tone', SfmTone.warning),
    );
  });

  testWidgets('⌘K opens the command palette too', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester, size: const Size(1440, 900));
    await tester.sendKeyDownEvent(LogicalKeyboardKey.metaLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.keyK);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.metaLeft);
    await tester.pumpAndSettle();
    expect(find.text('Type a command'), findsOneWidget);
  });

  testWidgets('Sign out in the command palette goes to the sign-in screen', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester, size: const Size(1440, 900));
    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.keyK);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await tester.pumpAndSettle();
    await tester.enterText(paletteField, 'sign out');
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/login');
  });

  testWidgets('a destination opens its branch; the current one goes back to its first page', (
    tester,
  ) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester, location: '/file/n1');
    final bar = find.byType(NavigationBar);
    await tester.tap(find.descendant(of: bar, matching: find.text('Files')));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/browse/${h.account!.rootId}'); // root takes the root's id
    await tester.tap(find.descendant(of: bar, matching: find.text('Transfers')));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/transfers');
  });

  testWidgets('on a phone, favorites and trash light up Files, and admin lights up Settings', (
    tester,
  ) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester);
    int selected() => tester.widget<NavigationBar>(find.byType(NavigationBar)).selectedIndex;
    Future<int> at(String location) async {
      tester.container().read(routerProvider).go(location);
      await tester.pumpAndSettle();
      return selected();
    }

    expect(selected(), 0);
    expect(await at('/transfers'), 2);
    expect(await at('/trash'), 1);
    expect(await at('/favorites'), 1);
    expect(await at('/admin/users'), 3);
    expect(await at('/settings'), 3);
  });

  testWidgets('the shell shows the offline indicator while the server cannot be reached', (
    tester,
  ) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester);
    expect(find.text('Offline'), findsNothing);
    h.server.offline = true;
    tester.container().invalidate(sessionControllerProvider);
    await tester.pumpAndSettle();
    expect(find.text('Offline'), findsOneWidget);
  });

  group('after an offline start', () {
    /// Online once (the user and the lists are saved), then started while the server is away.
    Future<AppHarness> offlineStart(WidgetTester tester, {String location = '/home'}) async {
      final h = await AppHarness.create(tester);
      h.liveEvents = true;
      h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', [1]);
      await h.pump(tester, location: location);
      h.server.offline = true;
      await tester.pumpWidget(const SizedBox());
      await h.pump(tester, location: location);
      expect(find.text('Offline'), findsOneWidget);
      return h;
    }

    testWidgets('a call the server answers brings the app back online at once', (tester) async {
      final h = await offlineStart(tester);
      h.server.offline = false;
      h.server.seedFile(h.account!, h.account!.rootId, 'b.txt', [2]);
      await tester.fling(find.text('Recent'), const Offset(0, 400), 1000); // pull to refresh
      await tester.pumpAndSettle();
      expect(find.text('b.txt'), findsOneWidget);
      expect(find.text('Offline'), findsNothing);
      final session = tester.container().read(sessionControllerProvider).value;
      expect(session, isA<SignedIn>().having((s) => s.offline, 'offline', isFalse));
    });

    testWidgets('left alone, the app asks the server again and its events flow', (tester) async {
      final docs = 'Docs';
      final h = await AppHarness.create(tester);
      h.liveEvents = true;
      final folder = h.server.seedFolder(h.account!, h.account!.rootId, docs);
      await h.pump(tester, location: '/browse/${folder.id}');
      h.server.offline = true;
      await tester.pumpWidget(const SizedBox());
      await h.pump(tester, location: '/browse/${folder.id}');
      expect(find.text('Offline'), findsOneWidget);
      h.server.offline = false;
      await h.waitFor(
        tester,
        () => find.text('Offline').evaluate().isEmpty,
        step: const Duration(seconds: 1),
      );
      // Another device adds a file: the server says so, and the folder shows it.
      h.server.seedFile(h.account!, folder.id, 'new.txt', [1]);
      h.server.emit('node.changed', {
        'space_id': h.account!.spaceId,
        'node_id': 'x',
        'op': 'node_created',
        'seq': 1,
      });
      await h.waitFor(tester, () => find.text('new.txt').evaluate().isNotEmpty);
    });
  });

  testWidgets('a phone turned sideways reaches every destination and sees the status', (
    tester,
  ) async {
    final h = await AppHarness.create(tester, admin: true);
    await h.pump(tester, size: const Size(915, 388)); // a 412 x 915 phone, less the status bar
    expect(tester.takeException(), isNull);
    expect(tester.getRect(find.text('Not encrypted')).bottom, lessThanOrEqualTo(388));
    final rail = find.byType(NavigationRail);
    final admin = find.descendant(of: rail, matching: find.text('Admin'));
    await tester.scrollUntilVisible(
      admin,
      50,
      scrollable: find.descendant(
        of: find.ancestor(of: rail, matching: find.byType(SingleChildScrollView)),
        matching: find.byType(Scrollable),
      ),
    );
    await tester.tap(admin);
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/admin/users');
  });

  testWidgets('the app follows the saved theme and language', (tester) async {
    final h = await AppHarness.create(tester);
    await tester.runAsync(() async {
      await h.cache.putSetting('settings.theme', 'dark');
      await h.cache.putSetting('settings.locale', 'pt');
    });
    await h.pump(tester);
    final bar = find.byType(NavigationBar);
    expect(find.descendant(of: bar, matching: find.text('Início')), findsOneWidget);
    expect(Theme.of(tester.element(bar)).brightness, Brightness.dark);
  });

  testWidgets('signing out after visiting two screens with upload buttons', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester);
    final bar = find.byType(NavigationBar);
    await tester.tap(find.descendant(of: bar, matching: find.text('Files')));
    await tester.pumpAndSettle();
    await tester.tap(find.descendant(of: bar, matching: find.text('Home')));
    await tester.pumpAndSettle();
    // The shell keeps both branches; leaving it animates heroes, and two buttons with the default
    // hero tag in one route would fail.
    await tester.runAsync(
      () => tester.container().read(sessionControllerProvider.notifier).signOut(),
    );
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/login');
  });
}
