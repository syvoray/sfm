// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:convert';

import 'package:dio/dio.dart';
import 'package:flutter/foundation.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/models.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_app/src/preview/legacy_material_scope.dart';
import 'package:sfm_app/src/preview/preview_builders.dart';
import 'package:sfm_app/src/preview/preview_spec.dart';
import 'package:sfm_app/src/providers.dart';
import 'package:sfm_app/src/router.dart';

import '../support/harness.dart';

/// The fake's answers, with every change (not a GET) answered a second late, as a phone network
/// may: the user has moved on by then.
class _SlowChanges implements HttpClientAdapter {
  _SlowChanges(this._inner);

  final HttpClientAdapter _inner;

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    if (options.method != 'GET') {
      await Future<void>.delayed(const Duration(seconds: 1));
    }
    return _inner.fetch(options, requestStream, cancelFuture);
  }

  @override
  void close({bool force = false}) => _inner.close(force: force);
}

void main() {
  group('a change still on its way when the user moves on', () {
    Future<(AppHarness, FakeNode)> open(WidgetTester tester, String tab) async {
      final h = await AppHarness.create(tester);
      final a = h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', utf8.encode('one'));
      h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', utf8.encode('two'));
      h.adapter = _SlowChanges(h.server.adapter());
      await h.pump(tester, location: '/file/${a.id}?tab=$tab');
      return (h, a);
    }

    Future<void> moveOn(WidgetTester tester) async {
      await tester.tap(find.text('Preview'));
      await tester.pumpAndSettle();
      await tester.pump(const Duration(seconds: 2)); // the server answers
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
    }

    testWidgets('a tag added', (tester) async {
      final (h, a) = await open(tester, 'details');
      await tester.enterText(find.byKey(const Key('tags.add')), 'urgent');
      await tester.testTextInput.receiveAction(TextInputAction.done);
      await tester.pump();
      await moveOn(tester);
      final file = tester.container().read(fileProvider(a.id)).value!.value;
      expect(file.tags.map((t) => t.name), ['urgent']); // and the detail knows
    });

    testWidgets('a version restored', (tester) async {
      final (h, a) = await open(tester, 'versions');
      await tester.tap(find.text('Restore this version'));
      await tester.pump();
      await moveOn(tester);
      final file = tester.container().read(fileProvider(a.id)).value!.value;
      expect(file.versionNo, 3);
    });

    testWidgets('a favorite set', (tester) async {
      final (h, a) = await open(tester, 'details');
      await tester.tap(find.byKey(const Key('file.favorite')));
      await tester.pump();
      // The detail goes away: another page of its branch (a destination left keeps it built).
      tester.container().read(routerProvider).go('/browse/${h.account!.rootId}');
      await tester.pumpAndSettle();
      await tester.pump(const Duration(seconds: 2));
      await tester.pumpAndSettle();
      expect(tester.takeException(), isNull);
      final file = await tester.runAsync(() => tester.container().read(fileProvider(a.id).future));
      expect(file!.value.favorite, isTrue); // read again after the change
    });
  });

  testWidgets('the route chooses the tab', (tester) async {
    final h = await AppHarness.create(tester);
    final a = h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', utf8.encode('one'));
    h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', utf8.encode('two'));
    await h.pump(tester, location: '/file/${a.id}?tab=versions');
    for (final text in ['Version 2', 'Current', 'Version 1']) {
      expect(find.text(text), findsOneWidget, reason: text);
    }
    // Newest first.
    expect(
      tester.getTopLeft(find.text('Version 2')).dy,
      lessThan(tester.getTopLeft(find.text('Version 1')).dy),
    );
  });

  testWidgets('text preview shows the start of the file and says when it is cut', (tester) async {
    final h = await AppHarness.create(tester);
    final big = h.server.seedFile(
      h.account!,
      h.account!.rootId,
      'big.txt',
      List.filled(1048577, 0x61),
    );
    await h.pump(tester, location: '/file/${big.id}');
    expect(find.byKey(const Key('preview.text')), findsOneWidget);
    expect(find.text('Showing the first 1.0 MB.'), findsOneWidget);
  });

  testWidgets('markdown preview renders inside the legacy scope', (tester) async {
    final h = await AppHarness.create(tester);
    final md = h.server.seedFile(
      h.account!,
      h.account!.rootId,
      'README.md',
      utf8.encode('# Title\n\nSome *text*.'),
      mime: 'text/markdown',
    );
    await h.pump(tester, location: '/file/${md.id}');
    expect(find.byType(LegacyMaterialScope), findsOneWidget);
    expect(find.textContaining('Title'), findsWidgets);
    expect(tester.takeException(), isNull);
  });

  testWidgets('large markdown shows as plain text', (tester) async {
    final h = await AppHarness.create(tester);
    final md = h.server.seedFile(
      h.account!,
      h.account!.rootId,
      'NOTES.md',
      utf8.encode('# Title\n\nSome *text*.\n' * 3000), // 72,000 characters
      mime: 'text/markdown',
    );
    await h.pump(tester, location: '/file/${md.id}');
    expect(find.byKey(const Key('preview.markdown')), findsOneWidget);
    expect(find.byType(LegacyMaterialScope), findsNothing);
  });

  testWidgets('code preview highlights by extension', (tester) async {
    final h = await AppHarness.create(tester);
    final py = h.server.seedFile(
      h.account!,
      h.account!.rootId,
      'main.py',
      utf8.encode('def f():\n    return 1\n'),
      mime: 'text/x-python',
    );
    await h.pump(tester, location: '/file/${py.id}');
    final code = tester.widget<SelectableText>(find.byKey(const Key('preview.code')));
    expect(code.textSpan!.children!.length, greaterThan(1));
  });

  testWidgets('pdf and media previews receive the page and the position from the route', (
    tester,
  ) async {
    final h = await AppHarness.create(tester);
    final pdf = h.server.seedFile(
      h.account!,
      h.account!.rootId,
      'c.pdf',
      utf8.encode('%PDF-1.4'),
      mime: 'application/pdf',
    );
    final video = h.server.seedFile(h.account!, h.account!.rootId, 'v.mp4', [
      0,
      0,
      0,
      24,
    ], mime: 'video/mp4');
    final seen = <PreviewKind, PreviewRequest>{};
    PreviewBuilder capture(PreviewKind kind) => (context, file, request) {
      seen[kind] = request;
      return const SizedBox();
    };
    final builders = [
      previewBuildersProvider.overrideWith(
        (ref) => {for (final kind in PreviewKind.values) kind: capture(kind)},
      ),
    ];
    await h.pump(tester, location: '/file/${pdf.id}?page=3', extra: builders);
    await h.pump(tester, location: '/file/${video.id}?t=754000', extra: builders);
    expect(seen[PreviewKind.pdf]!.page, 3);
    expect(seen[PreviewKind.video]!.position, const Duration(milliseconds: 754000));
  });

  testWidgets('on Linux a video falls back to open with', (tester) async {
    debugDefaultTargetPlatformOverride = TargetPlatform.linux;
    addTearDown(() => debugDefaultTargetPlatformOverride = null);
    final h = await AppHarness.create(tester);
    final video = h.server.seedFile(h.account!, h.account!.rootId, 'v.mp4', [
      0,
      0,
      0,
      24,
    ], mime: 'video/mp4');
    await h.pump(tester, location: '/file/${video.id}');
    expect(
      find.text("Video can't play inside the app on this system. Open it with another app."),
      findsOneWidget,
    );
    expect(find.byKey(const Key('file.openWith')), findsOneWidget);
  });

  testWidgets('other formats open with the platform', (tester) async {
    final h = await AppHarness.create(tester);
    final zip = h.server.seedFile(h.account!, h.account!.rootId, 'archive.zip', [
      80,
      75,
      3,
      4,
    ], mime: 'application/zip');
    await h.pump(tester, location: '/file/${zip.id}');
    expect(find.text('No preview for this kind of file.'), findsOneWidget);
    await tester.runAsync(() async {
      await tester.tap(find.byKey(const Key('file.openWith')));
      for (var i = 0; i < 100 && h.platform.openedWith.isEmpty; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 10));
      }
    });
    expect(h.platform.openedWith.single, endsWith('archive.zip'));
  });

  testWidgets('restoring an old version makes it current', (tester) async {
    final h = await AppHarness.create(tester);
    final a = h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', utf8.encode('one'));
    h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', utf8.encode('two'));
    await h.pump(tester, location: '/file/${a.id}?tab=versions');
    await tester.tap(find.text('Restore this version'));
    await tester.pumpAndSettle();
    expect(find.text('Version 3'), findsOneWidget);
    expect(utf8.decode(h.server.contentOf(a.id)!), 'one');
  });

  testWidgets('details show size and type, mark AI tags and add a tag', (tester) async {
    final h = await AppHarness.create(tester);
    final a = h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', List.filled(1536, 0x61));
    // As on the server, only the AI marks a tag as the AI's (a client sending source ai gets a
    // user tag).
    h.server.setAiTags(a.id, ['reajuste']);
    await h.pump(tester, location: '/file/${a.id}?tab=details');
    expect(find.text('1.5 KB'), findsOneWidget);
    expect(find.text('text/plain'), findsOneWidget);
    expect(find.byTooltip('Applied by the AI'), findsOneWidget);
    await tester.enterText(find.byKey(const Key('tags.add')), 'aluguel');
    await tester.testTextInput.receiveAction(TextInputAction.done);
    await tester.pumpAndSettle();
    final tagged = (await tester.runAsync(() => h.api().files.file(a.id)))!;
    expect(tagged.tags.map((t) => (t.name, t.source)), [
      ('aluguel', ApiTagSource.user), // listed by name
      ('reajuste', ApiTagSource.ai),
    ]);
  });

  testWidgets('the favorite button toggles the favorite', (tester) async {
    final h = await AppHarness.create(tester);
    final a = h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', [1]);
    await h.pump(tester, location: '/file/${a.id}');
    await tester.tap(find.byKey(const Key('file.favorite')));
    await tester.pumpAndSettle();
    expect((await tester.runAsync(() => h.api().files.file(a.id)))!.favorite, isTrue);
  });

  testWidgets('wide screens show the folder list beside the detail', (tester) async {
    final h = await AppHarness.create(tester);
    final a = h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', [1]);
    h.server.seedFile(h.account!, h.account!.rootId, 'b.txt', [2]);
    await h.pump(tester, location: '/file/${a.id}', size: const Size(1440, 900));
    expect(find.text('b.txt'), findsOneWidget);
    expect(find.text('Preview'), findsOneWidget);
  });

  testWidgets('an unknown tab opens the first; the back arrow goes to the folder', (tester) async {
    final h = await AppHarness.create(tester);
    final a = h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', utf8.encode('one'));
    await h.pump(tester, location: '/file/${a.id}?tab=nope');
    expect(find.byKey(const Key('preview.text')), findsOneWidget);
    await tester.tap(find.byType(BackButton));
    await tester.pumpAndSettle();
    expect(h.locationOf(tester), '/browse/${h.account!.rootId}');
  });

  testWidgets('large code shows as plain text', (tester) async {
    final h = await AppHarness.create(tester);
    final js = h.server.seedFile(
      h.account!,
      h.account!.rootId,
      'big.js',
      utf8.encode('var a = 1;\n' * 2100), // 23,100 characters: seconds to highlight on a phone
      mime: 'text/javascript',
    );
    await h.pump(tester, location: '/file/${js.id}');
    expect(find.byKey(const Key('preview.code')), findsOneWidget);
    expect(find.byType(SelectableText), findsNothing);
  });

  testWidgets('an image can be zoomed eight times', (tester) async {
    final h = await AppHarness.create(tester);
    final png = h.server.seedFile(h.account!, h.account!.rootId, 'a.png', [1], mime: 'image/png');
    await h.pump(tester, location: '/file/${png.id}');
    expect(tester.widget<InteractiveViewer>(find.byType(InteractiveViewer)).maxScale, 8);
  });

  testWidgets('removing an AI tag sends the list without it', (tester) async {
    final h = await AppHarness.create(tester);
    final a = h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', [1]);
    h.server.setAiTags(a.id, ['reajuste']);
    await h.pump(tester, location: '/file/${a.id}?tab=details');
    await tester.tap(find.byTooltip('Delete'));
    await tester.pumpAndSettle();
    expect(find.byTooltip('Applied by the AI'), findsNothing);
    final file = (await tester.runAsync(() => h.api().files.file(a.id)))!;
    expect(file.tags, isEmpty);
  });

  testWidgets('offline, the detail shows the saved file under the banner', (tester) async {
    final h = await AppHarness.create(tester);
    final a = h.server.seedFile(h.account!, h.account!.rootId, 'a.txt', [1]);
    await h.pump(tester, location: '/file/${a.id}?tab=details');
    h.server.offline = true;
    tester.container().invalidate(fileProvider(a.id));
    await tester.pumpAndSettle();
    expect(find.text('Offline. Showing what was saved on this device.'), findsOneWidget);
    expect(find.text('text/plain'), findsOneWidget);
  });

  testWidgets('the header shows the badges and what the favorite button will do', (tester) async {
    final h = await AppHarness.create(tester);
    final a = h.server.seedFile(
      h.account!,
      h.account!.rootId,
      'a.txt',
      [1],
      pipeline: {'version_id': 'v', 'status': 'processing', 'stages': <String, Object?>{}},
    );
    await h.pump(tester, location: '/file/${a.id}?tab=details');
    expect(find.text('Analyzing'), findsOneWidget);
    expect(find.byTooltip('Add to favorites'), findsOneWidget);
    await tester.tap(find.byKey(const Key('file.favorite')));
    await tester.pumpAndSettle();
    expect(find.byTooltip('Remove from favorites'), findsOneWidget);
    await tester.tap(find.byKey(const Key('file.favorite')));
    await tester.pumpAndSettle();
    expect(find.byTooltip('Add to favorites'), findsOneWidget);
    expect((await tester.runAsync(() => h.api().files.file(a.id)))!.favorite, isFalse);
  });
}
