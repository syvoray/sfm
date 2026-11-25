// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter/gestures.dart';
import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_ui/sfm_ui.dart';

Future<void> pumpIn(
  WidgetTester tester,
  Widget child, {
  Size size = const Size(390, 844),
  ThemeData? theme,
}) async {
  tester.view.physicalSize = size;
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.reset);
  await tester.pumpWidget(
    MaterialApp(
      theme: theme ?? SfmTheme.light(),
      home: Scaffold(body: child),
    ),
  );
}

const destinations = [
  SfmDestination(icon: Icons.home_outlined, selectedIcon: Icons.home, label: 'Home'),
  SfmDestination(icon: Icons.folder_outlined, selectedIcon: Icons.folder, label: 'Files'),
];

void main() {
  testWidgets('the scaffold adapts its navigation to the width', (tester) async {
    int? tapped;
    Widget scaffold() => SfmAdaptiveScaffold(
      destinations: destinations,
      selectedIndex: 0,
      onDestinationSelected: (i) => tapped = i,
      body: const Text('body'),
      title: 'SFM',
      status: const [Text('status')],
    );
    for (final (width, finder) in [
      (390.0, find.byType(NavigationBar)),
      (800.0, find.byType(NavigationRail)),
      (1300.0, find.byKey(const Key('sfm.sidebar'))),
    ]) {
      tester.view.physicalSize = Size(width, 900);
      tester.view.devicePixelRatio = 1;
      await tester.pumpWidget(MaterialApp(theme: SfmTheme.light(), home: scaffold()));
      expect(finder, findsOneWidget, reason: '$width');
      expect(find.text('status'), findsOneWidget, reason: '$width');
    }
    await tester.tap(find.text('Files'));
    expect(tapped, 1);
    tester.view.reset();
  });

  testWidgets('on a phone, statuses too wide for one line take two', (tester) async {
    await pumpIn(
      tester,
      SfmAdaptiveScaffold(
        destinations: destinations,
        selectedIndex: 0,
        onDestinationSelected: (_) {},
        body: const SizedBox.shrink(),
        status: const [
          SizedBox(key: Key('a'), width: 300, height: 20),
          SizedBox(key: Key('b'), width: 300, height: 20),
        ],
      ),
    );
    expect(tester.takeException(), isNull);
    final (a, b) = (
      tester.getRect(find.byKey(const Key('a'))),
      tester.getRect(find.byKey(const Key('b'))),
    );
    expect((b.top, a.center.dx, b.center.dx), (a.bottom, 195, 195));
  });

  testWidgets('on a short screen the destinations scroll and the status stays in sight', (
    tester,
  ) async {
    final seven = [
      for (final label in ['Home', 'Files', 'Favorites', 'Trash', 'Transfers', 'Settings', 'Admin'])
        SfmDestination(icon: Icons.circle_outlined, selectedIcon: Icons.circle, label: label),
    ];
    // A phone turned sideways (915 x 388), and a desktop window made short.
    for (final size in [const Size(915, 388), const Size(1300, 420)]) {
      tester.view.physicalSize = size;
      tester.view.devicePixelRatio = 1;
      await tester.pumpWidget(
        MaterialApp(
          theme: SfmTheme.light(),
          home: SfmAdaptiveScaffold(
            destinations: seven,
            selectedIndex: 0,
            onDestinationSelected: (_) {},
            body: const Text('body'),
            status: const [SizedBox(height: 40, child: Text('status'))],
          ),
        ),
      );
      expect(tester.takeException(), isNull, reason: '$size');
      expect(tester.getRect(find.text('status')).bottom, lessThanOrEqualTo(size.height));
      await tester.scrollUntilVisible(
        find.text('Admin'),
        50,
        scrollable: find.byType(Scrollable).first,
      );
      expect(tester.getRect(find.text('Admin')).bottom, lessThanOrEqualTo(size.height));
    }
    tester.view.reset();
  });

  testWidgets('breadcrumbs collapse the middle into a menu', (tester) async {
    String? selected;
    await pumpIn(
      tester,
      SfmBreadcrumbs(
        items: [
          for (final l in ['A', 'B', 'C', 'D', 'E', 'F']) SfmCrumb(id: l.toLowerCase(), label: l),
        ],
        onSelected: (id) => selected = id,
      ),
    );
    expect(['A', 'E', 'F'].map(find.text), everyElement(findsOneWidget));
    expect(find.text('C'), findsNothing);
    await tester.tap(find.byKey(const Key('sfm.breadcrumbs.more')));
    await tester.pumpAndSettle();
    expect(['B', 'C', 'D'].map(find.text), everyElement(findsOneWidget));
    await tester.tap(find.text('C'));
    await tester.pumpAndSettle();
    expect(selected, 'c');
  });

  testWidgets('file tiles and rows show selection, badges and both kinds of press', (tester) async {
    var longPressed = false;
    Offset? secondary;
    await pumpIn(
      tester,
      Column(
        children: [
          SizedBox(
            width: 160,
            height: 200,
            child: SfmFileTile(
              title: 'contrato.pdf',
              subtitle: 'Legal',
              selected: true,
              thumbnail: const SfmThumbnail(icon: Icons.picture_as_pdf),
              badges: const [SfmStatusBadge(label: 'Processing')],
            ),
          ),
          SfmFileRow(
            title: 'notes.txt',
            leading: const SfmThumbnail(icon: Icons.description),
            onLongPress: () => longPressed = true,
            onSecondaryTapDown: (d) => secondary = d.globalPosition,
          ),
        ],
      ),
    );
    expect(find.byIcon(Icons.check_circle), findsOneWidget);
    expect(find.text('Processing'), findsOneWidget);
    await tester.longPress(find.text('notes.txt'));
    expect(longPressed, isTrue);
    await tester.tap(find.text('notes.txt'), buttons: kSecondaryMouseButton);
    expect(secondary, isNotNull);
  });

  testWidgets('a thumbnail falls back to its icon', (tester) async {
    await pumpIn(tester, const SfmThumbnail(icon: Icons.image));
    expect(find.byIcon(Icons.image), findsOneWidget);
    await pumpIn(
      tester,
      SfmThumbnail(icon: Icons.image, image: MemoryImage(Uint8List.fromList(onePixelPng))),
    );
    expect(find.byType(Image), findsOneWidget);
    expect(find.byIcon(Icons.image), findsOneWidget); // while the image loads
  });

  testWidgets('chips, badges and banners take their colors from the tone', (tester) async {
    var deleted = false;
    await pumpIn(
      tester,
      Column(
        children: [
          SfmChip(
            label: 'reajuste',
            icon: Icons.auto_awesome,
            tone: SfmTone.ai,
            onDeleted: () => deleted = true,
            deleteTooltip: 'Remove',
          ),
          const SfmStatusBadge(label: 'Processing', busy: true),
          const SfmBanner(message: 'Not encrypted', tone: SfmTone.warning, icon: Icons.lock_open),
        ],
      ),
    );
    final context = tester.element(find.text('reajuste'));
    expect(toneColors(context, SfmTone.ai), (
      SfmTokens.light.aiContainer,
      SfmTokens.light.onAiContainer,
    ));
    final banner = tester.widget<Material>(
      find.ancestor(of: find.text('Not encrypted'), matching: find.byType(Material)).first,
    );
    expect(banner.color, SfmTokens.light.warningContainer);
    expect(find.byType(CircularProgressIndicator), findsOneWidget);
    await tester.tap(find.byTooltip('Remove'));
    expect(deleted, isTrue);
  });

  testWidgets('a banner puts its actions under the message on a narrow screen', (tester) async {
    Future<(Rect, Rect)> layout(Size size) async {
      await pumpIn(
        tester,
        SfmBanner(
          message: 'The recording was not sent: the server could not read it.',
          tone: SfmTone.danger,
          icon: Icons.error_outline,
          actions: [
            TextButton(onPressed: () {}, child: const Text('Discard')),
            TextButton(onPressed: () {}, child: const Text('Send again')),
          ],
        ),
        size: size,
      );
      return (
        tester.getRect(find.textContaining('The recording')),
        tester.getRect(find.text('Send again')),
      );
    }

    final (narrowText, narrowAction) = await layout(const Size(320, 640));
    expect(narrowText.width, greaterThan(200));
    expect(narrowAction.top, greaterThanOrEqualTo(narrowText.bottom));
    final (wideText, wideAction) = await layout(const Size(800, 600));
    expect(wideAction.left, greaterThanOrEqualTo(wideText.right));
    expect(wideAction.top, lessThan(wideText.bottom));
  });

  testWidgets('the search field submits trimmed text and ignores blanks', (tester) async {
    final submitted = <String>[];
    await pumpIn(tester, SfmSearchField(hintText: 'Search or ask…', onSubmitted: submitted.add));
    await tester.enterText(find.byType(TextField), '   ');
    await tester.testTextInput.receiveAction(TextInputAction.search);
    await tester.enterText(find.byType(TextField), '  reajuste 2023 ');
    await tester.testTextInput.receiveAction(TextInputAction.search);
    expect(submitted, ['reajuste 2023']);
  });

  testWidgets('empty state and error view show what they are given', (tester) async {
    var retried = false;
    await pumpIn(
      tester,
      Column(
        children: [
          const SfmEmptyState(icon: Icons.folder_open, title: 'Empty', message: 'Nothing here'),
          SfmErrorView(title: 'Failed', onRetry: () => retried = true, retryLabel: 'Try again'),
        ],
      ),
    );
    expect(['Empty', 'Nothing here', 'Failed'].map(find.text), everyElement(findsOneWidget));
    await tester.tap(find.text('Try again'));
    expect(retried, isTrue);
  });

  testWidgets('the command palette filters, runs with Enter and closes with Escape', (
    tester,
  ) async {
    final ran = <String>[];
    final commands = [
      for (final (id, label) in [('home', 'Home'), ('trash', 'Trash'), ('transfers', 'Transfers')])
        SfmCommand(id: id, label: label, icon: Icons.circle, onSelected: () => ran.add(id)),
    ];
    await pumpIn(
      tester,
      Builder(
        builder: (context) => TextButton(
          onPressed: () => SfmCommandPalette.show(
            context,
            commands: commands,
            hintText: 'Type a command',
            emptyText: 'No command',
          ),
          child: const Text('open'),
        ),
      ),
    );
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    await tester.enterText(find.byType(TextField), 'TRA');
    await tester.pump();
    expect(find.text('Trash'), findsOneWidget);
    expect(find.text('Transfers'), findsOneWidget);
    expect(find.text('Home'), findsNothing);
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pumpAndSettle();
    expect(ran, ['trash']);
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    await tester.sendKeyEvent(LogicalKeyboardKey.escape);
    await tester.pumpAndSettle();
    expect(find.byType(TextField), findsNothing);
  });

  testWidgets('short breadcrumbs show every crumb; the last is not a button; crumbs take drops', (
    tester,
  ) async {
    final wrapped = <String>[];
    await pumpIn(
      tester,
      SfmBreadcrumbs(
        items: const [
          SfmCrumb(id: 'r', label: 'Root'),
          SfmCrumb(id: 'd', label: 'Docs'),
          SfmCrumb(id: 'x', label: 'Here'),
        ],
        onSelected: (_) {},
        dropTargetBuilder: (crumb, child) {
          wrapped.add(crumb.id);
          return child;
        },
      ),
    );
    expect(find.byKey(const Key('sfm.breadcrumbs.more')), findsNothing);
    expect(['Root', 'Docs', 'Here'].map(find.text), everyElement(findsOneWidget));
    expect(find.widgetWithText(TextButton, 'Here'), findsNothing);
    expect(wrapped, ['r', 'd']);
  });

  testWidgets('the palette moves with the arrows, ignores accents, says when nothing matches', (
    tester,
  ) async {
    final ran = <String>[];
    final commands = [
      for (final (id, label) in [
        ('home', 'Início'),
        ('transfers', 'Transferências'),
        ('trash', 'Lixeira'),
      ])
        SfmCommand(
          id: id,
          label: label,
          icon: Icons.circle,
          shortcutLabel: id == 'home' ? 'Ctrl+1' : null,
          onSelected: () => ran.add(id),
        ),
    ];
    await pumpIn(
      tester,
      Builder(
        builder: (context) => TextButton(
          onPressed: () => SfmCommandPalette.show(
            context,
            commands: commands,
            hintText: 'Type',
            emptyText: 'No command',
          ),
          child: const Text('open'),
        ),
      ),
    );
    Future<void> open() async {
      await tester.tap(find.text('open'));
      await tester.pumpAndSettle();
    }

    await open();
    expect(find.text('Ctrl+1'), findsOneWidget);
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowUp);
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pumpAndSettle();
    expect(ran, ['transfers']);
    await open();
    await tester.enterText(find.byType(TextField), 'INICIO');
    await tester.pump();
    expect(find.text('Início'), findsOneWidget);
    expect(find.text('Lixeira'), findsNothing);
    await tester.enterText(find.byType(TextField), 'zz');
    await tester.pump();
    expect(find.text('No command'), findsOneWidget);
    await tester.sendKeyEvent(LogicalKeyboardKey.enter); // nothing to run
    await tester.enterText(find.byType(TextField), '');
    await tester.pump();
    await tester.tap(find.text('Lixeira'));
    await tester.pumpAndSettle();
    expect(ran, ['transfers', 'trash']);
  });

  testWidgets('an error without a retry label has no button; tones map to their pairs', (
    tester,
  ) async {
    await pumpIn(tester, const SfmErrorView(title: 'Failed', retryLabel: 'Try again'));
    expect(find.byType(FilledButton), findsNothing);
    await pumpIn(tester, SfmErrorView(title: 'Failed', onRetry: () {}));
    expect(find.byType(FilledButton), findsNothing);
    final context = tester.element(find.text('Failed'));
    final scheme = Theme.of(context).colorScheme;
    expect(toneColors(context, SfmTone.neutral), (
      scheme.surfaceContainerHighest,
      scheme.onSurfaceVariant,
    ));
    expect(toneColors(context, SfmTone.info), (scheme.primaryContainer, scheme.onPrimaryContainer));
    expect(toneColors(context, SfmTone.success), (
      SfmTokens.light.successContainer,
      SfmTokens.light.onSuccessContainer,
    ));
    expect(toneColors(context, SfmTone.warning), (
      SfmTokens.light.warningContainer,
      SfmTokens.light.onWarningContainer,
    ));
    expect(toneColors(context, SfmTone.danger), (scheme.errorContainer, scheme.onErrorContainer));
  });

  testWidgets('a selected tile says so and taps go through', (tester) async {
    var taps = 0;
    final handle = tester.ensureSemantics();
    await pumpIn(
      tester,
      SizedBox(
        width: 160,
        height: 200,
        child: SfmFileTile(
          title: 'a.pdf',
          selected: true,
          thumbnail: const SfmThumbnail(icon: Icons.picture_as_pdf, semanticLabel: 'PDF'),
          onTap: () => taps++,
        ),
      ),
    );
    await tester.tap(find.text('a.pdf'));
    expect(taps, 1);
    expect(
      tester.getSemantics(find.byType(SfmFileTile)),
      isSemantics(isSelected: true, isButton: true, hasTapAction: true, label: 'PDF\na.pdf'),
    );
    handle.dispose();
  });

  testWidgets('a selected row shows the check in place of its picture', (tester) async {
    await pumpIn(
      tester,
      const SfmFileRow(
        title: 'a.txt',
        selected: true,
        leading: SfmThumbnail(icon: Icons.description),
      ),
    );
    expect(find.byIcon(Icons.check_circle), findsOneWidget);
    expect(find.byIcon(Icons.description), findsNothing);
  });

  testWidgets('typing in the palette brings the highlight back to the first match', (tester) async {
    final ran = <String>[];
    final commands = [
      for (final (id, label) in [('a', 'Alpha'), ('b', 'Beta'), ('c', 'Gamma')])
        SfmCommand(id: id, label: label, icon: Icons.circle, onSelected: () => ran.add(id)),
    ];
    await pumpIn(
      tester,
      Builder(
        builder: (context) => TextButton(
          onPressed: () => SfmCommandPalette.show(
            context,
            commands: commands,
            hintText: 'Type',
            emptyText: 'None',
          ),
          child: const Text('open'),
        ),
      ),
    );
    await tester.tap(find.text('open'));
    await tester.pumpAndSettle();
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.sendKeyEvent(LogicalKeyboardKey.arrowDown);
    await tester.enterText(find.byType(TextField), 'ta'); // Beta
    await tester.pump();
    await tester.sendKeyEvent(LogicalKeyboardKey.enter);
    await tester.pumpAndSettle();
    expect(ran, ['b']);
  });
}

/// A valid 1×1 PNG (one pixel of the brand blue), 70 bytes.
const onePixelPng = <int>[
  0x89,
  0x50,
  0x4E,
  0x47,
  0x0D,
  0x0A,
  0x1A,
  0x0A,
  0x00,
  0x00,
  0x00,
  0x0D,
  0x49,
  0x48,
  0x44,
  0x52,
  0x00,
  0x00,
  0x00,
  0x01,
  0x00,
  0x00,
  0x00,
  0x01,
  0x08,
  0x06,
  0x00,
  0x00,
  0x00,
  0x1F,
  0x15,
  0xC4,
  0x89,
  0x00,
  0x00,
  0x00,
  0x0D,
  0x49,
  0x44,
  0x41,
  0x54,
  0x78,
  0xDA,
  0x63,
  0x30,
  0x0D,
  0xB8,
  0xF3,
  0x1F,
  0x00,
  0x04,
  0x80,
  0x02,
  0x61,
  0x80,
  0xD0,
  0x4B,
  0x4B,
  0x00,
  0x00,
  0x00,
  0x00,
  0x49,
  0x45,
  0x4E,
  0x44,
  0xAE,
  0x42,
  0x60,
  0x82,
];
