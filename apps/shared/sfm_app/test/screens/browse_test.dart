// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:convert';

import 'package:flutter/gestures.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_app/src/providers.dart';
import 'package:sfm_app/src/router.dart';
import 'package:sfm_core/platform.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../support/harness.dart';

void main() {
  late AppHarness h;
  late FakeNode docs;
  late FakeNode a;
  Future<void> open(WidgetTester tester, {Size size = const Size(390, 844)}) async {
    h = await AppHarness.create(tester);
    docs = h.server.seedFolder(h.account!, h.account!.rootId, 'Docs');
    h.server.seedFolder(h.account!, docs.id, 'Taxes');
    a = h.server.seedFile(h.account!, docs.id, 'a.txt', utf8.encode('abc'));
    h.server.seedFile(h.account!, docs.id, 'c.txt', utf8.encode('0123456789'));
    await h.pump(tester, location: '/browse/${docs.id}', size: size);
  }

  Future<void> menuAction(WidgetTester tester, String nodeId, String action) async {
    await tester.tap(find.byKey(Key('node.menu.$nodeId')));
    await tester.pumpAndSettle();
    await tester.tap(find.text(action).last);
    await tester.pumpAndSettle();
  }

  testWidgets('lists children folders first, as a list and as a grid', (tester) async {
    await open(tester);
    final names = tester
        .widgetList<SfmFileRow>(find.byType(SfmFileRow))
        .map((r) => r.title)
        .toList();
    expect(names, ['Taxes', 'a.txt', 'c.txt']);
    await tester.tap(find.byKey(const Key('browse.view')));
    await tester.pumpAndSettle();
    expect(find.byType(SfmFileTile), findsNWidgets(3));
  });

  testWidgets('files in the listing show their badges without another request', (tester) async {
    h = await AppHarness.create(tester);
    final photo = h.server.seedFile(
      h.account!,
      h.account!.rootId,
      'foto.jpg',
      [1],
      mime: 'image/jpeg',
      pipeline: {'version_id': 'v', 'status': 'partial', 'stages': <String, Object?>{}},
    );
    await h.pump(tester, location: '/browse/root');
    expect(
      find.descendant(
        of: find.widgetWithText(SfmFileRow, 'foto.jpg'),
        matching: find.byType(SfmStatusBadge),
      ),
      findsOneWidget,
    );
    expect(h.server.count('GET', '/v1/files/${photo.id}'), 0);
  });

  testWidgets('breadcrumbs lead back up', (tester) async {
    await open(tester);
    await tester.tap(find.text('Taxes'));
    await tester.pumpAndSettle();
    await tester.tap(find.descendant(of: find.byType(SfmBreadcrumbs), matching: find.text('Docs')));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/browse/${docs.id}');
    expect(
      find.descendant(of: find.byType(SfmBreadcrumbs), matching: find.text('My files')),
      findsOneWidget,
    );
  });

  testWidgets('a new folder appears in the list', (tester) async {
    await open(tester);
    await tester.tap(find.byTooltip('New folder'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField).last, '2024');
    await tester.tap(find.text('Create'));
    await tester.pumpAndSettle();
    expect(find.text('2024'), findsOneWidget);
    expect(h.server.nodeAt(h.account!, '/Docs/2024')!.kind, 'folder');
  });

  testWidgets('renaming onto an existing name shows the conflict', (tester) async {
    await open(tester);
    await menuAction(tester, a.id, 'Rename');
    await tester.enterText(find.byType(TextField).last, 'C.TXT');
    await tester.tap(find.text('Save'));
    await tester.pumpAndSettle();
    expect(find.text('An item with this name already exists here.'), findsOneWidget);
    expect(h.server.nodeAt(h.account!, '/Docs/a.txt'), isNotNull);
  });

  testWidgets('multi-select sends items to the trash', (tester) async {
    await open(tester);
    await tester.longPress(find.text('a.txt'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('c.txt'));
    await tester.pumpAndSettle();
    expect(find.text('2 selected'), findsOneWidget);
    await tester.tap(find.byTooltip('Move to trash'));
    await tester.pumpAndSettle();
    expect(find.text('a.txt'), findsNothing);
    expect(find.text('c.txt'), findsNothing);
    expect(h.server.nodeAt(h.account!, '/Docs/a.txt'), isNull);
  });

  testWidgets('move uses the folder picker', (tester) async {
    await open(tester);
    await menuAction(tester, a.id, 'Move');
    await tester.tap(find.descendant(of: find.byType(Dialog), matching: find.text('Taxes')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Move here'));
    await tester.pumpAndSettle();
    expect(h.server.nodeAt(h.account!, '/Docs/Taxes/a.txt'), isNotNull);
  });

  testWidgets('uploading picks through PlatformServices into this folder', (tester) async {
    await open(tester);
    h.platform.pickFilesResults.add([
      PickedFile(path: '${h.dir.path}/n.txt', name: 'n.txt', size: 3, modified: DateTime.utc(2023)),
    ]);
    await tester.tap(find.byTooltip('Upload files'));
    await tester.pumpAndSettle();
    final t = tester.container().read(transferManagerProvider).current.single;
    expect((t.name, t.parentId), ('n.txt', docs.id));
    expect(find.text('1 upload started'), findsOneWidget);
  });

  testWidgets('the browser shows saved items and the offline banner', (tester) async {
    await open(tester);
    h.server.offline = true;
    tester.container().invalidate(childrenProvider);
    await tester.pumpAndSettle();
    expect(find.text('Offline. Showing what was saved on this device.'), findsOneWidget);
    expect(find.text('a.txt'), findsOneWidget);
  });

  testWidgets('items shared into the app are offered for the open folder', (tester) async {
    await open(tester);
    h.platform.share([
      IncomingFile(
        PickedFile(
          path: '${h.dir.path}/s.pdf',
          name: 's.pdf',
          size: 4,
          modified: DateTime.utc(2023),
        ),
      ),
    ]);
    await tester.pumpAndSettle();
    expect(find.text('Upload 1 item to Docs?'), findsOneWidget);
    await tester.tap(find.text('Upload'));
    await tester.pumpAndSettle();
    final t = tester.container().read(transferManagerProvider).current.single;
    expect((t.name, t.parentId), ('s.pdf', docs.id));
  });

  testWidgets('on a desktop, Delete trashes the selection and F2 renames', (tester) async {
    await open(tester, size: const Size(1440, 900));
    await tester.tap(find.text('c.txt'));
    await tester.pumpAndSettle();
    await tester.sendKeyEvent(LogicalKeyboardKey.f2);
    await tester.pumpAndSettle();
    expect(find.text('Rename'), findsWidgets);
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pumpAndSettle();
    await tester.sendKeyEvent(LogicalKeyboardKey.delete);
    await tester.pumpAndSettle();
    expect(h.server.nodeAt(h.account!, '/Docs/c.txt'), isNull);
  });

  testWidgets('dragging a file onto a folder moves it', (tester) async {
    await open(tester, size: const Size(1440, 900));
    final drag = await tester.startGesture(
      tester.getCenter(find.text('a.txt')),
      kind: PointerDeviceKind.mouse,
    );
    await tester.pump(kLongPressTimeout);
    await drag.moveTo(tester.getCenter(find.text('Taxes')));
    await tester.pump();
    await drag.up();
    await tester.pumpAndSettle();
    expect(h.server.nodeAt(h.account!, '/Docs/Taxes/a.txt'), isNotNull);
  });

  testWidgets('on a wide touch screen a finger scrolls the rows and moves nothing', (tester) async {
    h = await AppHarness.create(tester);
    docs = h.server.seedFolder(h.account!, h.account!.rootId, 'Docs');
    h.server.seedFolder(h.account!, docs.id, 'Archive');
    for (var i = 0; i < 40; i++) {
      h.server.seedFile(h.account!, docs.id, 'f${'$i'.padLeft(3, '0')}.txt', [1]);
    }
    // A 10-inch Android tablet in landscape.
    await h.pump(tester, location: '/browse/${docs.id}', size: const Size(1280, 800));
    Future<void> swipe(Offset from, Offset to) async {
      final finger = await tester.startGesture(from, kind: PointerDeviceKind.touch);
      for (var i = 1; i <= 10; i++) {
        await finger.moveTo(Offset.lerp(from, to, i / 10)!);
        await tester.pump(const Duration(milliseconds: 16));
      }
      await finger.up();
      await tester.pumpAndSettle();
    }

    // Down from a file to the folder row above it: what a drag would drop there.
    await swipe(tester.getCenter(find.text('f002.txt')), tester.getCenter(find.text('Archive')));
    expect(h.server.nodeAt(h.account!, '/Docs/f002.txt'), isNotNull);
    final before = tester.getTopLeft(find.text('f005.txt')).dy;
    await swipe(
      tester.getCenter(find.text('f008.txt')),
      tester.getCenter(find.text('f008.txt')) - const Offset(0, 300),
    );
    final after = find.text('f005.txt').evaluate().isEmpty
        ? double.negativeInfinity
        : tester.getTopLeft(find.text('f005.txt')).dy;
    expect(after, lessThan(before - 100)); // the list scrolled under the finger
  });

  testWidgets('a change on the server refreshes the open folder', (tester) async {
    h = await AppHarness.create(tester);
    h.liveEvents = true;
    docs = h.server.seedFolder(h.account!, h.account!.rootId, 'Docs');
    await h.pump(tester, location: '/browse/${docs.id}');
    h.server.seedFile(h.account!, docs.id, 'new.txt', [1]);
    h.server.emit('node.changed', {
      'space_id': h.account!.spaceId,
      'node_id': 'x',
      'op': 'node_created',
      'seq': 1,
    });
    await tester.pump(const Duration(milliseconds: 350));
    await tester.pumpAndSettle();
    expect(find.text('new.txt'), findsOneWidget);
  });

  const desktop = Size(1440, 900);

  List<String> listed(WidgetTester tester) =>
      tester.widgetList<SfmFileRow>(find.byType(SfmFileRow)).map((r) => r.title).toList();

  testWidgets('copy uses the folder picker and keeps the original', (tester) async {
    await open(tester);
    await menuAction(tester, a.id, 'Copy');
    await tester.tap(find.descendant(of: find.byType(Dialog), matching: find.text('Taxes')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Copy here'));
    await tester.pumpAndSettle();
    expect(h.server.nodeAt(h.account!, '/Docs/Taxes/a.txt'), isNotNull);
    expect(h.server.nodeAt(h.account!, '/Docs/a.txt'), isNotNull);
  });

  testWidgets('the folder picker goes up; a folder being moved cannot be opened', (tester) async {
    await open(tester);
    final taxes = h.server.nodeAt(h.account!, '/Docs/Taxes')!;
    await menuAction(tester, taxes.id, 'Move');
    final dialog = find.byType(Dialog);
    await tester.tap(find.descendant(of: dialog, matching: find.text('Taxes')));
    await tester.pumpAndSettle();
    expect(find.descendant(of: dialog, matching: find.text('Docs')), findsOneWidget);
    await tester.tap(find.descendant(of: dialog, matching: find.byIcon(Icons.arrow_upward)));
    await tester.pumpAndSettle();
    expect(find.descendant(of: dialog, matching: find.text('My files')), findsOneWidget);
    await tester.tap(find.text('Move here'));
    await tester.pumpAndSettle();
    expect(h.server.nodeAt(h.account!, '/Taxes'), isNotNull);
  });

  testWidgets('download queues the file', (tester) async {
    await open(tester);
    await menuAction(tester, a.id, 'Download');
    final transfers = tester.container().read(transferManagerProvider);
    await h.waitFor(tester, () => transfers.current.isNotEmpty); // its folder is made on disk
    final t = transfers.current.single;
    expect(t.kind, TransferKind.download);
    expect(t.name, 'a.txt');
  });

  testWidgets('on a desktop, Ctrl+A selects all, Esc clears, a double click opens', (tester) async {
    await open(tester, size: desktop);
    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await tester.sendKeyEvent(LogicalKeyboardKey.keyA);
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await tester.pumpAndSettle();
    expect(find.text('3 selected'), findsOneWidget);
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pumpAndSettle();
    expect(find.text('3 selected'), findsNothing);
    await tester.tap(find.text('Taxes'));
    await tester.pump(const Duration(milliseconds: 50));
    await tester.tap(find.text('Taxes'));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/browse/${h.server.nodeAt(h.account!, '/Docs/Taxes')!.id}');
  });

  testWidgets('on a desktop, Shift and Ctrl add to the selection and Enter opens', (tester) async {
    await open(tester, size: desktop);
    await tester.tap(find.text('Taxes'));
    await tester.pumpAndSettle();
    await tester.sendKeyDownEvent(LogicalKeyboardKey.shiftLeft);
    await tester.tap(find.text('c.txt'));
    await tester.sendKeyUpEvent(LogicalKeyboardKey.shiftLeft);
    await tester.pumpAndSettle();
    expect(find.text('3 selected'), findsOneWidget);
    await tester.tap(find.text('a.txt'));
    await tester.pumpAndSettle();
    expect(find.text('1 selected'), findsOneWidget);
    await tester.sendKeyDownEvent(LogicalKeyboardKey.controlLeft);
    await tester.tap(find.text('c.txt'));
    await tester.sendKeyUpEvent(LogicalKeyboardKey.controlLeft);
    await tester.pumpAndSettle();
    expect(find.text('2 selected'), findsOneWidget);
    await tester.tap(find.text('a.txt'));
    await tester.pumpAndSettle();
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/file/${a.id}');
  });

  testWidgets('a right click opens the menu; renaming selects the name without its extension', (
    tester,
  ) async {
    await open(tester, size: desktop);
    await tester.tap(find.text('a.txt'), buttons: kSecondaryButton);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Rename').last);
    await tester.pumpAndSettle();
    final field = tester.widget<TextField>(find.byType(TextField));
    expect(field.controller!.text, 'a.txt');
    expect(field.controller!.selection, const TextSelection(baseOffset: 0, extentOffset: 1));
  });

  testWidgets('the order menu sorts by size, folders first', (tester) async {
    await open(tester);
    await tester.tap(find.byIcon(Icons.sort));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Size'));
    await tester.pumpAndSettle();
    expect(listed(tester), ['Taxes', 'c.txt', 'a.txt']);
  });

  testWidgets('the grid is kept in browse.view and comes back', (tester) async {
    await open(tester);
    await tester.tap(find.byKey(const Key('browse.view')));
    await tester.pumpAndSettle();
    expect(await tester.runAsync(() => h.cache.setting('browse.view')), 'grid');
    final again = await AppHarness.create(tester);
    again.server.seedFile(again.account!, again.account!.rootId, 'z.txt', [1]);
    await tester.runAsync(() => again.cache.putSetting('browse.view', 'grid'));
    await again.pump(tester, location: '/browse/root');
    expect(find.widgetWithText(SfmFileTile, 'z.txt'), findsOneWidget);
    expect(find.byType(SfmFileRow), findsNothing);
  });

  testWidgets('the back arrow goes up; an empty folder says so', (tester) async {
    await open(tester);
    await tester.tap(find.text('Taxes'));
    await tester.pumpAndSettle();
    expect(find.text('This folder is empty.'), findsOneWidget);
    await tester.tap(find.byType(BackButton));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/browse/${docs.id}');
  });

  testWidgets('dragging onto a level of the path moves there', (tester) async {
    await open(tester, size: desktop);
    final taxes = h.server.nodeAt(h.account!, '/Docs/Taxes')!;
    h.server.seedFile(h.account!, taxes.id, 't.txt', [1]);
    tester.container().read(routerProvider).go('/browse/${taxes.id}');
    await tester.pumpAndSettle();
    final crumb = find.descendant(of: find.byType(SfmBreadcrumbs), matching: find.text('Docs'));
    final drag = await tester.startGesture(
      tester.getCenter(find.text('t.txt')),
      kind: PointerDeviceKind.mouse,
    );
    await drag.moveTo(tester.getCenter(crumb));
    await tester.pump();
    await drag.up();
    await tester.pumpAndSettle();
    expect(h.server.nodeAt(h.account!, '/Docs/t.txt'), isNotNull);
  });

  testWidgets('more items come as the list reaches its end', (tester) async {
    h = await AppHarness.create(tester);
    final many = h.server.seedFolder(h.account!, h.account!.rootId, 'Many');
    for (var i = 0; i < 105; i++) {
      h.server.seedFile(h.account!, many.id, 'f${'$i'.padLeft(3, '0')}.txt', [1]);
    }
    await h.pump(tester);
    tester.container().read(routerProvider).go('/browse/${many.id}');
    // A page of 100 passes Dio's 50 KB mark and is decoded on an isolate, in real time.
    final browser = find.byType(CustomScrollView); // home lists these files too, under Recent
    await h.waitFor(
      tester,
      () => find.descendant(of: browser, matching: find.text('f000.txt')).evaluate().isNotEmpty,
    );
    await tester.scrollUntilVisible(
      find.text('f104.txt'),
      600,
      scrollable: find.descendant(of: browser, matching: find.byType(Scrollable)).first,
    );
    expect(find.text('f104.txt'), findsOneWidget);
  });

  testWidgets('a folder that cannot load offers to try again', (tester) async {
    h = await AppHarness.create(tester);
    docs = h.server.seedFolder(h.account!, h.account!.rootId, 'Docs');
    h.server.seedFile(h.account!, docs.id, 'a.txt', [1]);
    h.server.failNext(
      'GET',
      '/v1/nodes/${docs.id}/children',
      FakeResponse.problem(403, 'forbidden'),
    );
    await h.pump(tester, location: '/browse/${docs.id}');
    expect(find.text('Something went wrong.'), findsOneWidget);
    await tester.tap(find.text('Try again'));
    await tester.pumpAndSettle();
    expect(find.text('a.txt'), findsOneWidget);
  });

  testWidgets('on a phone the screen menu leads to Trash; an upload of a folder goes here', (
    tester,
  ) async {
    h = await AppHarness.create(tester);
    h.platform.capabilities = const PlatformCapabilities(
      dragAndDrop: false,
      folderUpload: true,
      backgroundTransfers: false,
      shareIntake: true,
      revealInFileManager: false,
      saveAs: false,
    );
    docs = h.server.seedFolder(h.account!, h.account!.rootId, 'Docs');
    await h.pump(tester, location: '/browse/${docs.id}');
    h.platform.nextFolder = PickedFolder(
      path: '${h.dir.path}/Fotos',
      name: 'Fotos',
      entries: [
        PickedFolderEntry(
          relativePath: 'a.jpg',
          isDirectory: false,
          size: 1,
          modified: DateTime.utc(2023),
        ),
      ],
      skipped: 0,
    );
    await tester.tap(find.byTooltip('Upload folder'));
    await tester.pumpAndSettle();
    expect(h.server.nodeAt(h.account!, '/Docs/Fotos'), isNotNull);
    expect(tester.container().read(transferManagerProvider).current.single.name, 'a.jpg');
    await tester.tap(
      find.descendant(of: find.byType(AppBar), matching: find.byTooltip('Show menu')),
    );
    await tester.pumpAndSettle();
    await tester.tap(find.text('Trash'));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/trash');
  });

  testWidgets('outside the browser a share goes to My files; Cancel uploads nothing', (
    tester,
  ) async {
    await open(tester);
    tester.container().read(routerProvider).go('/home');
    await tester.pumpAndSettle();
    PickedFile file(String name) =>
        PickedFile(path: '${h.dir.path}/$name', name: name, size: 4, modified: DateTime.utc(2023));
    h.platform.share([IncomingFile(file('x.pdf'))]);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(tester.container().read(transferManagerProvider).current, isEmpty);
    h.platform.share([IncomingFile(file('s.pdf')), IncomingFile(file('t.pdf'))]);
    await tester.pumpAndSettle();
    expect(find.text('Upload 2 items to My files?'), findsOneWidget);
    await tester.tap(find.text('Upload'));
    await tester.pumpAndSettle();
    final current = tester.container().read(transferManagerProvider).current;
    expect(current.map((t) => t.parentId).toSet(), {h.account!.rootId});
    expect(find.text('2 uploads started'), findsOneWidget);
  });

  testWidgets('a finished upload refreshes its folder at once', (tester) async {
    final uploads = StreamController<List<Transfer>>();
    addTearDown(uploads.close);
    h = await AppHarness.create(tester);
    docs = h.server.seedFolder(h.account!, h.account!.rootId, 'Docs');
    await h.pump(
      tester,
      location: '/browse/${docs.id}',
      extra: [transfersProvider.overrideWith((ref) => uploads.stream)],
    );
    h.server.seedFile(h.account!, docs.id, 'up.txt', [1]);
    Transfer upload(TransferStatus status) => Transfer(
      id: 't1',
      kind: TransferKind.upload,
      status: status,
      name: 'up.txt',
      localPath: '${h.dir.path}/up.txt',
      bytesDone: 1,
      bytesTotal: 1,
      createdAt: DateTime.utc(2026),
      parentId: docs.id,
    );
    uploads.add([upload(TransferStatus.running)]);
    await tester.pumpAndSettle();
    expect(find.text('up.txt'), findsNothing);
    uploads.add([upload(TransferStatus.completed)]);
    await tester.pumpAndSettle();
    expect(find.text('up.txt'), findsOneWidget);
    final asked = h.server.count('GET', '/v1/nodes/${docs.id}/children');
    uploads.add([upload(TransferStatus.completed)]); // the same news again
    await tester.pumpAndSettle();
    expect(h.server.count('GET', '/v1/nodes/${docs.id}/children'), asked);
  });

  testWidgets('the lists refresh 300 ms after the last event that changes them', (tester) async {
    final events = StreamController<SfmServerEvent>();
    addTearDown(events.close);
    h = await AppHarness.create(tester);
    h.liveEvents = true; // the events come from this test's stream instead
    docs = h.server.seedFolder(h.account!, h.account!.rootId, 'Docs');
    await h.pump(
      tester,
      location: '/browse/${docs.id}',
      extra: [eventStreamProvider.overrideWith((ref) => events.stream)],
    );
    h.server.seedFile(h.account!, docs.id, 'new.txt', [1]);
    int asked() => h.server.count('GET', '/v1/nodes/${docs.id}/children');
    var before = asked();
    events.add(const SfmServerEvent('tag.created', {}));
    await tester.pump(const Duration(milliseconds: 400));
    expect(asked(), before); // not an event that changes the lists
    events.add(const SfmServerEvent('pipeline.progress', {}));
    await tester.pump(const Duration(milliseconds: 350));
    await tester.pump(const Duration(milliseconds: 50)); // the request leaves
    expect(asked(), before + 1);
    before = asked();
    events.add(const SfmServerEvent('node.changed', {}));
    await tester.pump(const Duration(milliseconds: 200));
    events.add(const SfmServerEvent(SfmServerEvent.reconnected, {}));
    await tester.pump(const Duration(milliseconds: 200));
    expect(asked(), before); // 200 ms after the last event: not yet
    await tester.pump(const Duration(milliseconds: 150));
    await tester.pumpAndSettle();
    expect(asked(), before + 1);
    expect(find.text('new.txt'), findsOneWidget);
  });

  testWidgets('a shared folder is offered for the open folder and keeps its tree', (tester) async {
    await open(tester);
    h.platform.share([
      IncomingFolder(
        PickedFolder(
          path: '${h.dir.path}/Fotos',
          name: 'Fotos',
          entries: [
            PickedFolderEntry(
              relativePath: 'viagem/a.jpg',
              isDirectory: false,
              size: 1,
              modified: DateTime.utc(2023),
            ),
          ],
          skipped: 0,
        ),
      ),
    ]);
    await tester.pumpAndSettle();
    expect(find.text('Upload 1 item to Docs?'), findsOneWidget);
    await tester.tap(find.text('Upload'));
    await tester.pumpAndSettle();
    expect(h.server.nodeAt(h.account!, '/Docs/Fotos/viagem'), isNotNull);
    expect(tester.container().read(transferManagerProvider).current.single.name, 'a.jpg');
  });

  test('children queries are the same by folder and order', () {
    expect(const ChildrenQuery('a'), const ChildrenQuery('a', sort: SfmNodeSort.name));
    expect(const ChildrenQuery('a').hashCode, const ChildrenQuery('a').hashCode);
    expect(const ChildrenQuery('a'), isNot(const ChildrenQuery('b')));
    expect(const ChildrenQuery('a'), isNot(const ChildrenQuery('a', sort: SfmNodeSort.size)));
  });
}
