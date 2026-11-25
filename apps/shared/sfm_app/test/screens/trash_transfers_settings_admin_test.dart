// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:convert';
import 'dart:io';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_app/src/l10n/sfm_localizations.dart';
import 'package:sfm_app/src/providers.dart';
import 'package:sfm_app/src/router.dart';
import 'package:sfm_app/src/screens/transfers/transfers_screen.dart';
import 'package:sfm_core/platform.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../support/harness.dart';

void main() {
  testWidgets('trash restores one item and deletes another forever after confirming', (
    tester,
  ) async {
    final h = await AppHarness.create(tester);
    final a = h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', [1]);
    final b = h.server.seedFile(h.account!, h.account!.rootId, 'b.txt', [2]);
    await tester.runAsync(() async {
      final api = h.api(); // inside runAsync: Dio's Future(...) never fires on the fake clock
      await api.nodes.trash(a.id);
      await api.nodes.trash(b.id);
      api.close();
    });
    await h.pump(tester, location: '/trash');
    await tester.tap(find.byKey(Key('trash.restore.${a.id}')));
    await tester.pumpAndSettle();
    expect(h.server.nodeAt(h.account!, '/a.txt'), isNotNull);
    await tester.tap(find.byKey(Key('trash.purge.${b.id}')));
    await tester.pumpAndSettle();
    expect(find.text('Delete "b.txt" forever? This cannot be undone.'), findsOneWidget);
    await tester.tap(find.text('Delete forever').last);
    await tester.pumpAndSettle();
    expect(find.text('The trash is empty.'), findsOneWidget);
  });

  testWidgets('a stalled upload shows why and can be retried', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester, location: '/transfers');
    h.server.offline = true;
    final file = File('${h.dir.path}/a.txt');
    await tester.runAsync(() => file.writeAsString('abc'));
    await tester.container().read(transferManagerProvider).uploadFiles([
      PickedFile(path: file.path, name: 'a.txt', size: 3, modified: DateTime.utc(2023)),
    ], parentId: h.account!.rootId);
    // Before each try the upload reads the file's length on disk (real time); between tries it
    // waits 2 + 4 + 8 + 16 + 32 s (the fake clock).
    await h.waitFor(
      tester,
      () => find.text('Failed: no progress after several tries').evaluate().isNotEmpty,
      step: const Duration(seconds: 4),
    );
    expect(find.text('Failed: no progress after several tries'), findsOneWidget);
    h.server.offline = false;
    await tester.tap(find.text('Try again'));
    await tester.pump();
    expect(
      tester.container().read(transferManagerProvider).current.single.status,
      isIn([TransferStatus.queued, TransferStatus.running]),
    );
  });

  testWidgets('a failed transfer can be given up and then cleared', (tester) async {
    final h = await AppHarness.create(tester);
    h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', [1]);
    await h.pump(tester, location: '/transfers');
    final file = File('${h.dir.path}/a.txt');
    await tester.runAsync(() => file.writeAsString('abc'));
    await tester
        .container()
        .read(transferManagerProvider)
        .uploadFiles(
          [PickedFile(path: file.path, name: 'a.txt', size: 3, modified: DateTime.utc(2023))],
          parentId: h.account!.rootId,
          onConflict: 'fail',
        );
    const failed = 'Failed: An item with this name already exists here.';
    await h.waitFor(tester, () => find.text(failed).evaluate().isNotEmpty);
    await tester.tap(find.text('Cancel'));
    await h.waitFor(tester, () => find.text('Canceled').evaluate().isNotEmpty);
    await tester.tap(find.text('Clear finished'));
    await h.waitFor(tester, () => find.text('a.txt').evaluate().isEmpty);
    expect(tester.container().read(transferManagerProvider).current, isEmpty);
  });

  testWidgets("the next account on this device does not see the last one's transfers", (
    tester,
  ) async {
    final h = await AppHarness.create(tester);
    final secret = h.server.seedFile(
      h.account!,
      h.account!.rootId,
      'salary-2026.pdf',
      utf8.encode('private'),
      mime: 'application/pdf',
    );
    h.server.seedUser(email: 'kid@example.com');
    await h.pump(tester, location: '/browse/root');
    await tester.tap(find.byKey(Key('node.menu.${secret.id}')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Download').last);
    await tester.pumpAndSettle();
    final manager = tester.container().read(transferManagerProvider);
    await h.waitFor(tester, () => manager.current.any((t) => t.status == TransferStatus.completed));
    await tester.runAsync(
      () => tester.container().read(sessionControllerProvider.notifier).signOut(),
    );
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('login.email')), 'kid@example.com');
    await tester.enterText(find.byKey(const Key('login.password')), SfmFakeServer.defaultPassword);
    await tester.tap(find.byKey(const Key('login.submit')));
    final transfers = find.descendant(
      of: find.byType(NavigationBar),
      matching: find.text('Transfers'),
    );
    await h.waitFor(tester, () => transfers.evaluate().isNotEmpty);
    expect(
      (tester.container().read(sessionControllerProvider).value! as SignedIn).user.email,
      'kid@example.com',
    );
    await tester.tap(transfers);
    await tester.pumpAndSettle();
    expect(find.text('salary-2026.pdf'), findsNothing);
    expect(find.text('Open with…'), findsNothing);
  });

  testWidgets('the trash and the downloads usage stay current once opened', (tester) async {
    final h = await AppHarness.create(tester);
    final a = h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', utf8.encode('abc'));
    final b = h.server.seedFile(h.account!, h.account!.rootId, 'b.txt', [1]);
    Future<void> tapBar(String label) async {
      await tester.tap(find.descendant(of: find.byType(NavigationBar), matching: find.text(label)));
      await tester.pumpAndSettle();
    }

    Future<void> go(String location) async {
      tester.container().read(routerProvider).go(location); // in the same app: kept built
      await tester.pumpAndSettle();
    }

    await h.pump(tester, location: '/trash');
    expect(find.text('The trash is empty.'), findsOneWidget);
    await go('/settings');
    expect(find.text('0 B of 1.0 GB'), findsOneWidget);
    await tapBar('Files');
    await tester.tap(find.byKey(Key('node.menu.${a.id}')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Download').last);
    await tester.pumpAndSettle();
    final manager = tester.container().read(transferManagerProvider);
    await h.waitFor(tester, () => manager.current.any((t) => t.status == TransferStatus.completed));
    await tester.tap(find.byKey(Key('node.menu.${b.id}')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Move to trash').last);
    await tester.pumpAndSettle();
    await tapBar('Settings');
    expect(find.text('3 B of 1.0 GB'), findsOneWidget);
    expect(
      tester.widget<TextButton>(find.widgetWithText(TextButton, 'Clear')).onPressed,
      isNotNull,
    );
    await go('/trash');
    expect(find.text('b.txt'), findsOneWidget);
  });

  testWidgets("the trash follows the server's changes", (tester) async {
    final h = await AppHarness.create(tester);
    h.liveEvents = true;
    final c = h.server.seedFile(h.account!, h.account!.rootId, 'c.txt', [1]);
    await h.pump(tester, location: '/trash');
    expect(find.text('The trash is empty.'), findsOneWidget);
    // Another device trashes a file: the server says so.
    await tester.runAsync(() async {
      final api = h.api();
      await api.nodes.trash(c.id);
      api.close();
    });
    h.server.emit('node.changed', {
      'space_id': h.account!.spaceId,
      'node_id': c.id,
      'op': 'node_trashed',
      'seq': 1,
    });
    await h.waitFor(tester, () => find.text('c.txt').evaluate().isNotEmpty);
    expect(find.text('c.txt'), findsOneWidget);
  });

  testWidgets('every trashed item can be reached, past the first page', (tester) async {
    final h = await AppHarness.create(tester);
    final ids = [
      for (var i = 0; i < 60; i++)
        h.server.seedFile(h.account!, h.account!.rootId, 't${'$i'.padLeft(2, '0')}.txt', [1]).id,
    ];
    await tester.runAsync(() async {
      final api = h.api();
      for (final id in ids) {
        await api.nodes.trash(id);
      }
      api.close();
    });
    await h.pump(tester, location: '/trash');
    await h.waitFor(tester, () => find.byType(SfmFileRow).evaluate().isNotEmpty);
    final last = find.byKey(Key('trash.restore.${ids.last}'));
    final first = find.byKey(Key('trash.restore.${ids.first}'));
    await tester.scrollUntilVisible(
      tester.any(last) ? first : last,
      600,
      scrollable: find.byType(Scrollable).last,
    );
    expect(tester.any(first) || tester.any(last), isTrue);
    expect(tester.container().read(trashProvider).value, hasLength(60));
  });

  testWidgets('theme and language change at once and are kept', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester, location: '/settings');
    await tester.tap(find.text('Dark'));
    await tester.pumpAndSettle();
    expect(tester.widget<MaterialApp>(find.byType(MaterialApp)).themeMode, ThemeMode.dark);
    await tester.tap(find.text('Português (Brasil)'));
    await tester.pumpAndSettle();
    expect(find.text('Início'), findsOneWidget);
    expect(
      (await h.cache.setting('settings.theme'), await h.cache.setting('settings.locale')),
      ('dark', 'pt'),
    );
  });

  testWidgets('downloaded files show their usage and can be cleared', (tester) async {
    final h = await AppHarness.create(tester);
    await tester.runAsync(() async {
      final path = await h.cache.downloadTarget('server-1', 'f1', 'v1', 'a.bin');
      File(path).writeAsBytesSync(List.filled(1536, 1));
      await h.cache.recordDownload('server-1', 'f1', 'v1', 1536);
    });
    await h.pump(tester, location: '/settings');
    expect(find.text('1.5 KB of 1.0 GB'), findsOneWidget);
    await tester.runAsync(() async => tester.tap(find.text('Clear')));
    await h.waitFor(tester, () => find.text('0 B of 1.0 GB').evaluate().isNotEmpty); // on disk
    expect(find.text('0 B of 1.0 GB'), findsOneWidget);
  });

  testWidgets('sessions mark this device and end another one', (tester) async {
    final h = await AppHarness.create(tester);
    final laptop = SfmApi(
      baseUrl: h.baseUrl,
      tokens: MemoryTokenStore(),
      adapter: h.server.adapter(),
    );
    await tester.runAsync(
      () => laptop.auth.login(
        email: h.account!.email,
        password: SfmFakeServer.defaultPassword,
        deviceName: 'Laptop',
        platform: ApiPlatform.linux,
      ),
    );
    await h.pump(tester, location: '/settings');
    await tester.scrollUntilVisible(find.text('Laptop'), 200);
    expect(find.text('This device'), findsOneWidget);
    await tester.ensureVisible(find.text('End session')); // centred in the row, below its title
    await tester.pumpAndSettle();
    await tester.tap(find.text('End session'));
    await tester.pumpAndSettle();
    expect(find.text('Laptop'), findsNothing);
    await tester.runAsync(() => expectLater(laptop.auth.me(), throwsA(isA<SfmApiException>())));
    laptop.close();
  });

  testWidgets('adding a server goes to the connect page', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester, location: '/settings');
    await tester.scrollUntilVisible(find.text('Add server'), 200);
    await tester.tap(find.text('Add server'));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/connect?add=1');
  });

  testWidgets('an admin creates a user and cannot demote the last admin', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester, location: '/admin/users');
    await tester.tap(find.text('New user'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('user.name')), 'Bob');
    await tester.enterText(find.byKey(const Key('user.email')), 'bob@example.com');
    await tester.enterText(find.byKey(const Key('user.password')), '12345678');
    await tester.tap(find.text('Create'));
    await tester.pumpAndSettle();
    expect(find.text('bob@example.com'), findsOneWidget);
    await tester.tap(find.text('admin@example.com'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('User').last);
    await tester.tap(find.text('Save'));
    await tester.pumpAndSettle();
    expect(find.text('The server needs at least one active administrator.'), findsOneWidget);
  });

  test('a failed transfer says why', () {
    final l10n = lookupSfmLocalizations(const Locale('en'));
    expect(transferFailure(l10n, 'upload_stalled'), 'no progress after several tries');
    expect(transferFailure(l10n, 'download_stalled'), 'no progress after several tries');
    expect(transferFailure(l10n, 'upload_too_large'), 'the file is larger than the server accepts');
    expect(transferFailure(l10n, 'name_conflict'), 'An item with this name already exists here.');
    expect(transferFailure(l10n, 'file_unreadable'), 'Something went wrong.');
    expect(transferFailure(l10n, null), 'Something went wrong.');
  });

  testWidgets('each transfer offers what its state allows', (tester) async {
    final h = await AppHarness.create(tester);
    Transfer t(
      String name,
      TransferStatus status, {
      TransferKind kind = TransferKind.upload,
      String? errorCode,
      int done = 0,
      int created = 0,
    }) => Transfer(
      id: name,
      kind: kind,
      status: status,
      name: name,
      localPath: '${h.dir.path}/$name',
      bytesDone: done,
      bytesTotal: 3072,
      createdAt: DateTime.utc(2026, 1, 1, 0, created),
      errorCode: errorCode,
      parentId: kind == TransferKind.upload && !name.startsWith('orphan') ? 'folder' : null,
    );
    final transfers = [
      t('queued.txt', TransferStatus.queued, created: 1),
      t('running.txt', TransferStatus.running, done: 1536, created: 2),
      t('paused.txt', TransferStatus.paused, created: 3),
      t('done.pdf', TransferStatus.completed, kind: TransferKind.download, done: 3072, created: 4),
      t('big.iso', TransferStatus.failed, errorCode: 'upload_too_large', created: 5),
      t('gone.txt', TransferStatus.canceled, created: 6),
      // A file of a folder that could not be made: no parent, nothing to retry.
      t('orphan.txt', TransferStatus.failed, errorCode: 'name_conflict', created: 7),
    ];
    await h.pump(
      tester,
      location: '/transfers',
      size: const Size(1440, 2400), // every row built at once
      extra: [transfersProvider.overrideWith((ref) => Stream.value(transfers))],
    );
    Finder row(String name) => find.ancestor(of: find.text(name), matching: find.byType(Card));
    Finder inRow(String name, String text) =>
        find.descendant(of: row(name), matching: find.text(text));
    expect(inRow('queued.txt', 'Waiting'), findsOneWidget);
    expect(inRow('queued.txt', 'Pause'), findsOneWidget);
    expect(inRow('queued.txt', 'Cancel'), findsOneWidget);
    expect(inRow('running.txt', '1.5 KB of 3.0 KB'), findsOneWidget);
    expect(inRow('running.txt', 'Pause'), findsOneWidget);
    expect(inRow('paused.txt', 'Paused'), findsOneWidget);
    expect(inRow('paused.txt', 'Resume'), findsOneWidget);
    expect(inRow('done.pdf', 'Done'), findsOneWidget);
    expect(inRow('big.iso', 'Failed: the file is larger than the server accepts'), findsOneWidget);
    expect(inRow('big.iso', 'Try again'), findsOneWidget);
    expect(inRow('big.iso', 'Cancel'), findsOneWidget);
    expect(
      inRow('orphan.txt', 'Failed: An item with this name already exists here.'),
      findsOneWidget,
    );
    expect(inRow('orphan.txt', 'Try again'), findsNothing);
    expect(inRow('orphan.txt', 'Cancel'), findsOneWidget);
    expect(inRow('gone.txt', 'Canceled'), findsOneWidget);
    expect(inRow('gone.txt', 'Try again'), findsNothing);
    // Newest first.
    expect(
      tester.getTopLeft(find.text('gone.txt')).dy,
      lessThan(tester.getTopLeft(find.text('queued.txt')).dy),
    );
    await tester.tap(inRow('done.pdf', 'Open with…'));
    await tester.pumpAndSettle();
    expect(h.platform.openedWith, ['${h.dir.path}/done.pdf']);
    expect(
      tester.widget<TextButton>(find.widgetWithText(TextButton, 'Clear finished')).onPressed,
      isNotNull,
    );
  });

  testWidgets('without transfers the screen says so and has nothing to clear', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester, location: '/transfers');
    expect(find.text('No transfers.'), findsOneWidget);
    expect(
      tester.widget<TextButton>(find.widgetWithText(TextButton, 'Clear finished')).onPressed,
      isNull,
    );
  });

  testWidgets('Cancel keeps an item in the trash', (tester) async {
    final h = await AppHarness.create(tester);
    final b = h.server.seedFile(h.account!, h.account!.rootId, 'b.txt', [2]);
    await tester.runAsync(() async {
      final api = h.api();
      await api.nodes.trash(b.id);
      api.close();
    });
    await h.pump(tester, location: '/trash');
    await tester.tap(find.byKey(Key('trash.purge.${b.id}')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(find.text('b.txt'), findsOneWidget);
  });

  testWidgets('the language goes back to the system; the downloads limit changes', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester, location: '/settings');
    await tester.tap(find.text('Português (Brasil)'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Sistema').last);
    await tester.pumpAndSettle();
    expect(find.text('Home'), findsOneWidget);
    expect(tester.container().read(settingsControllerProvider).value!.localeTag, isNull);
    await tester.tap(find.text('4.0 GB'));
    await tester.pumpAndSettle();
    expect(find.text('0 B of 4.0 GB'), findsOneWidget);
    expect(h.cache.downloadsLimit, 4096 * 1024 * 1024);
  });

  testWidgets('on a phone an admin finds the user pages in Settings; a user does not', (
    tester,
  ) async {
    for (final admin in [true, false]) {
      final h = await AppHarness.create(tester, admin: admin);
      await h.pump(tester, location: '/settings');
      await tester.scrollUntilVisible(find.text('Sign out'), 200);
      expect(find.widgetWithText(ListTile, 'Users'), admin ? findsOneWidget : findsNothing);
      if (admin) {
        await tester.tap(find.widgetWithText(ListTile, 'Users'));
        await tester.pumpAndSettle();
        expect(h.locationOf(tester), '/admin/users');
      }
    }
  });

  testWidgets('Settings shows the versions and signs out', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(
      tester,
      location: '/settings',
      extra: [appVersionProvider.overrideWithValue('9.9.9')],
    );
    await tester.scrollUntilVisible(find.text('App 9.9.9 · Server 0.1.0'), 200);
    await tester.tap(find.text('Sign out'));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/login');
  });

  testWidgets('forgetting the server asks first and leads to the connect page', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester, location: '/settings');
    await tester.scrollUntilVisible(find.text('Forget'), 200);
    await tester.tap(find.text('Forget'));
    await tester.pumpAndSettle();
    expect(
      find.text('Forget nas.local? Its sign-in and the files saved from it leave this device.'),
      findsOneWidget,
    );
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/settings');
    expect(find.text('nas.local'), findsOneWidget);
    await tester.tap(find.text('Forget'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Forget').last);
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/connect');
  });

  testWidgets('a taken email stays in the dialog; a disabled account is marked', (tester) async {
    final h = await AppHarness.create(tester);
    h.server.seedUser(email: 'bob@example.com');
    await h.pump(tester, location: '/admin/users');
    await tester.tap(find.text('New user'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('user.name')), 'Bob');
    await tester.enterText(find.byKey(const Key('user.email')), 'bob@example.com');
    await tester.enterText(find.byKey(const Key('user.password')), '12345678');
    await tester.tap(find.text('Create'));
    await tester.pumpAndSettle();
    expect(find.text('This email is already in use.'), findsOneWidget);
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('bob@example.com'));
    await tester.pumpAndSettle();
    await tester.tap(find.byType(Switch));
    await tester.tap(find.text('Save'));
    await tester.pumpAndSettle();
    expect(find.text('Disabled'), findsOneWidget);
    expect(h.server.accountByEmail('bob@example.com')!.disabled, isTrue);
  });
}
