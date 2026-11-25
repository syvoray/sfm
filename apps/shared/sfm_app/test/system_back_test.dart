// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Android's back (the gesture or the button), as the platform sends it.

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';

import 'support/harness.dart';

void main() {
  /// Sends what Android sends for back; true when the app asked the system to close it.
  Future<bool> systemBack(WidgetTester tester) async {
    var left = false;
    tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(SystemChannels.platform, (
      call,
    ) async {
      if (call.method == 'SystemNavigator.pop') {
        left = true;
      }
      return null;
    });
    addTearDown(
      () => tester.binding.defaultBinaryMessenger.setMockMethodCallHandler(
        SystemChannels.platform,
        null,
      ),
    );
    await tester.binding.defaultBinaryMessenger.handlePlatformMessage(
      SystemChannels.navigation.name,
      SystemChannels.navigation.codec.encodeMethodCall(const MethodCall('popRoute')),
      (_) {},
    );
    await tester.pumpAndSettle();
    return left;
  }

  testWidgets('back goes up the folders, then to Home, and leaves the app from there', (
    tester,
  ) async {
    final h = await AppHarness.create(tester);
    final docs = h.server.seedFolder(h.account!, h.account!.rootId, 'Docs');
    final taxes = h.server.seedFolder(h.account!, docs.id, 'Taxes');
    await h.pump(tester, location: '/browse/${taxes.id}');
    expect(await systemBack(tester), isFalse);
    expect(h.locationOf(tester), '/browse/${docs.id}');
    expect(await systemBack(tester), isFalse);
    expect(h.locationOf(tester), '/browse/${h.account!.rootId}');
    expect(await systemBack(tester), isFalse);
    expect(h.locationOf(tester), '/home');
    expect(await systemBack(tester), isTrue);
  });

  testWidgets('back ends a selection before it leaves the folder', (tester) async {
    final h = await AppHarness.create(tester);
    final docs = h.server.seedFolder(h.account!, h.account!.rootId, 'Docs');
    h.server.seedFile(h.account!, docs.id, 'a.txt', [1]);
    await h.pump(tester, location: '/browse/${docs.id}');
    await tester.longPress(find.text('a.txt'));
    await tester.pumpAndSettle();
    expect(find.text('1 selected'), findsOneWidget);
    expect(await systemBack(tester), isFalse);
    expect(find.text('1 selected'), findsNothing);
    expect(h.locationOf(tester), '/browse/${docs.id}');
  });

  testWidgets('back closes an open dialog or menu and nothing else', (tester) async {
    final h = await AppHarness.create(tester);
    final docs = h.server.seedFolder(h.account!, h.account!.rootId, 'Docs');
    final a = h.server.seedFile(h.account!, docs.id, 'a.txt', [1]);
    await h.pump(tester, location: '/browse/${docs.id}');
    await tester.tap(find.byTooltip('New folder'));
    await tester.pumpAndSettle();
    expect(find.byType(AlertDialog), findsOneWidget);
    expect(await systemBack(tester), isFalse);
    expect(find.byType(AlertDialog), findsNothing);
    expect(h.locationOf(tester), '/browse/${docs.id}');
    await tester.tap(find.byKey(Key('node.menu.${a.id}')));
    await tester.pumpAndSettle();
    expect(find.text('Rename'), findsOneWidget);
    expect(await systemBack(tester), isFalse);
    expect(find.text('Rename'), findsNothing);
    expect(h.locationOf(tester), '/browse/${docs.id}');
  });

  testWidgets('a destination left behind does not take back from the one on show', (tester) async {
    final h = await AppHarness.create(tester);
    final docs = h.server.seedFolder(h.account!, h.account!.rootId, 'Docs');
    final taxes = h.server.seedFolder(h.account!, docs.id, 'Taxes');
    await h.pump(tester, location: '/browse/${taxes.id}', size: const Size(1440, 900));
    await tester.tap(
      find.descendant(of: find.byKey(const Key('sfm.sidebar')), matching: find.text('Favorites')),
    );
    await tester.pumpAndSettle();
    expect(await systemBack(tester), isFalse);
    expect(h.locationOf(tester), '/home'); // not the hidden folder's parent
  });

  testWidgets('back from a file goes to its folder, also beside the folder list', (tester) async {
    final h = await AppHarness.create(tester);
    final docs = h.server.seedFolder(h.account!, h.account!.rootId, 'Docs');
    final taxes = h.server.seedFolder(h.account!, docs.id, 'Taxes');
    final a = h.server.seedFile(h.account!, taxes.id, 'a.txt', [1]);
    await h.pump(tester, location: '/file/${a.id}');
    expect(await systemBack(tester), isFalse);
    expect(h.locationOf(tester), '/browse/${taxes.id}');
    await h.pump(tester, location: '/file/${a.id}', size: const Size(1440, 900));
    expect(await systemBack(tester), isFalse);
    expect(h.locationOf(tester), '/browse/${taxes.id}');
  });

  testWidgets('back from a destination goes to Home; from Add server, to Settings', (tester) async {
    final h = await AppHarness.create(tester);
    for (final destination in ['/favorites', '/trash', '/transfers', '/settings']) {
      await h.pump(tester, location: destination);
      expect(await systemBack(tester), isFalse, reason: destination);
      expect(h.locationOf(tester), '/home', reason: destination);
    }
    await h.pump(tester, location: '/settings');
    await tester.scrollUntilVisible(find.text('Add server'), 200);
    await tester.tap(find.text('Add server'));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/connect?add=1');
    expect(await systemBack(tester), isFalse);
    expect(h.locationOf(tester), '/settings');
  });

  testWidgets('back from the user pages goes to Home', (tester) async {
    final h = await AppHarness.create(tester);
    await h.pump(tester, location: '/admin/users', size: const Size(1440, 900));
    expect(await systemBack(tester), isFalse);
    expect(h.locationOf(tester), '/home');
  });
}
