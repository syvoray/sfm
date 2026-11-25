// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter/rendering.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/testing.dart';
import 'package:sfm_ui/testing.dart';

import '../support/harness.dart';

/// Real fonts and Portuguese, as on a device: the test font draws every letter as a square.
Future<(AppHarness, FakeNode)> _file(WidgetTester tester) async {
  final h = await AppHarness.create(tester, features: aiFeatures);
  final file = h.server.seedFile(h.account!, h.account!.rootId, 'contrato.pdf', [
    1,
  ], mime: 'application/pdf');
  await tester.runAsync(() => h.cache.putSetting('settings.locale', 'pt'));
  return (h, file);
}

void main() {
  setUpAll(loadReferenceFonts);

  for (final size in const [Size(390, 844), Size(320, 640)]) {
    testWidgets('on a ${size.width.toInt()} px phone the file tabs show their whole names', (
      tester,
    ) async {
      final (h, file) = await _file(tester);
      await h.pump(tester, location: '/file/${file.id}?tab=insights', size: size);
      final clipped = <String>[];
      for (final element
          in find.descendant(of: find.byType(TabBar), matching: find.byType(RichText)).evaluate()) {
        final paragraph = element.renderObject! as RenderParagraph;
        final needed = paragraph.getMaxIntrinsicWidth(double.infinity);
        if (paragraph.size.width + 0.5 < needed) {
          clipped.add(paragraph.text.toPlainText());
        }
      }
      expect(clipped, isEmpty, reason: 'five tabs that share a fixed width clip their names');
    });
  }

  testWidgets('on a 320 px phone a failed voice note says why in readable lines', (tester) async {
    final (h, file) = await _file(tester);
    h.server.failNext(
      'POST',
      '/v1/files/${file.id}/notes',
      FakeResponse.problem(422, 'audio_unreadable'),
    );
    final recorder = FakeVoiceRecorder();
    await h.pump(
      tester,
      location: '/file/${file.id}?tab=notes',
      size: const Size(320, 640),
      extra: [
        voiceRecorderFactoryProvider.overrideWithValue(() => recorder),
        voicePlayerFactoryProvider.overrideWithValue(FakeVoicePlayer.new),
        recordingsDirectoryProvider.overrideWith((ref) async => h.dir),
      ],
    );
    await tester.tap(find.byKey(const Key('sfm.recorder.record')));
    await tester.pump();
    await tester.pump(const Duration(seconds: 2));
    await tester.runAsync(() async {
      await tester.tap(find.byKey(const Key('sfm.recorder.stop')));
      for (var i = 0; i < 100 && h.server.count('POST', '/v1/files/${file.id}/notes') == 0; i++) {
        await Future<void>.delayed(const Duration(milliseconds: 10));
      }
      await Future<void>.delayed(const Duration(milliseconds: 30));
    });
    await tester.pumpAndSettle();
    final message = find.textContaining('A gravação não foi enviada');
    expect(message, findsOneWidget);
    // Descartar and Enviar de novo go under the message, which keeps the width.
    expect(tester.getSize(message).width, greaterThanOrEqualTo(120));
  });

  testWidgets('on a 390 px phone the index compressions keep their words whole', (tester) async {
    final (h, _) = await _file(tester);
    await h.pump(tester, location: '/admin/index', size: const Size(390, 844));
    double height(String label) => tester
        .getSize(
          find.descendant(
            of: find.byKey(const Key('index.quantization')),
            matching: find.text(label),
          ),
        )
        .height;
    final oneLine = height('Nenhuma');
    expect(height('Escalar (recomendado)'), oneLine);
    expect(height('Binária (menor, menos precisa)'), oneLine);
  });
}
