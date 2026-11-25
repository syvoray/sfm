// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';
import 'dart:math' as math;
import 'dart:typed_data';
import 'dart:ui';

import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_ui/sfm_ui.dart';
import 'package:sfm_ui/testing.dart';

double contrast(Color a, Color b) {
  final la = a.computeLuminance(), lb = b.computeLuminance();
  return (math.max(la, lb) + 0.05) / (math.min(la, lb) + 0.05);
}

void main() {
  test('both themes are Material 3 from the brand seed and carry the tokens', () {
    for (final (theme, brightness, tokens) in [
      (SfmTheme.light(), Brightness.light, SfmTokens.light),
      (SfmTheme.dark(), Brightness.dark, SfmTokens.dark),
    ]) {
      expect(theme.useMaterial3, isTrue);
      expect(theme.colorScheme.brightness, brightness);
      expect(
        theme.colorScheme.primary,
        ColorScheme.fromSeed(seedColor: SfmTheme.seed, brightness: brightness).primary,
      );
      expect(theme.extension<SfmTokens>(), tokens);
    }
  });

  test('the type scale is one step above Material', () {
    final text = SfmTheme.light().textTheme;
    expect(
      [
        text.bodyLarge!.fontSize,
        text.bodyMedium!.fontSize,
        text.bodySmall!.fontSize,
        text.titleMedium!.fontSize,
        text.labelLarge!.fontSize,
      ],
      [17, 15, 13, 18, 15],
    );
    expect(text.bodyLarge!.height, closeTo(26 / 17, 0.001));
    expect(text.titleLarge!.fontWeight, FontWeight.w600);
  });

  test('text on every color pair keeps a 4.5:1 contrast', () {
    for (final theme in [SfmTheme.light(), SfmTheme.dark()]) {
      final s = theme.colorScheme;
      final t = theme.extension<SfmTokens>()!;
      for (final (fg, bg) in [
        (s.onSurface, s.surface),
        (s.onPrimary, s.primary),
        (s.onPrimaryContainer, s.primaryContainer),
        (t.onSuccess, t.success),
        (t.onSuccessContainer, t.successContainer),
        (t.onWarning, t.warning),
        (t.onWarningContainer, t.warningContainer),
        (t.onAi, t.ai),
        (t.onAiContainer, t.aiContainer),
      ]) {
        expect(contrast(fg, bg), greaterThanOrEqualTo(4.5), reason: '$fg on $bg (${s.brightness})');
      }
    }
  });

  test('spacing is in multiples of 4 and corners are wide', () {
    const spaces = [
      SfmTokens.space1,
      SfmTokens.space2,
      SfmTokens.space3,
      SfmTokens.space4,
      SfmTokens.space5,
      SfmTokens.space6,
      SfmTokens.space8,
      SfmTokens.space10,
      SfmTokens.space12,
      SfmTokens.space16,
    ];
    expect(spaces.every((s) => s % 4 == 0), isTrue);
    final card = SfmTheme.light().cardTheme.shape! as RoundedRectangleBorder;
    expect(card.borderRadius, BorderRadius.circular(16));
  });

  test('widths choose the navigation and the list-detail split', () {
    expect([599.0, 600.0, 1199.0, 1200.0].map(SfmBreakpoints.layoutFor), [
      SfmLayout.compact,
      SfmLayout.medium,
      SfmLayout.medium,
      SfmLayout.expanded,
    ]);
    expect(
      (SfmBreakpoints.showsListAndDetail(899), SfmBreakpoints.showsListAndDetail(900)),
      (false, true),
    );
  });

  test('tokens interpolate between themes', () {
    expect(SfmTokens.light.lerp(SfmTokens.dark, 1), SfmTokens.dark);
    expect(SfmTokens.light.lerp(SfmTokens.dark, 0).ai, SfmTokens.light.ai);
  });

  test('reference fonts load from the SDK', () async {
    expect(File('${referenceFontsDirectory().path}/Roboto-Regular.ttf').existsSync(), isTrue);
    await loadReferenceFonts();
  });

  test('dialogs, fields, chips and navigation indicators get their shapes', () {
    final theme = SfmTheme.dark();
    expect(
      (theme.dialogTheme.shape! as RoundedRectangleBorder).borderRadius,
      BorderRadius.circular(28),
    );
    final input = theme.inputDecorationTheme;
    final border = input.border! as OutlineInputBorder;
    expect(
      (input.filled, border.borderRadius, border.borderSide),
      (true, BorderRadius.circular(12), BorderSide.none),
    );
    expect(theme.chipTheme.shape, const StadiumBorder());
    expect(theme.navigationBarTheme.indicatorShape, const StadiumBorder());
    expect(theme.navigationRailTheme.indicatorShape, const StadiumBorder());
    expect(theme.cardTheme.elevation, 0);
    expect(theme.textTheme.bodyMedium!.color, theme.colorScheme.onSurface);
  });

  testWidgets('the tokens of the context, changed one field at a time', (tester) async {
    late SfmTokens found;
    await tester.pumpWidget(
      Theme(
        data: SfmTheme.dark(),
        child: Builder(
          builder: (context) {
            found = SfmTokens.of(context);
            return const SizedBox();
          },
        ),
      ),
    );
    expect(found, SfmTokens.dark);
    final changed = SfmTokens.dark.copyWith(ai: const Color(0xFF000000));
    expect(
      (changed.ai, changed.onAi, changed == SfmTokens.dark),
      (const Color(0xFF000000), SfmTokens.dark.onAi, false),
    );
    expect(SfmTokens.light.copyWith(), SfmTokens.light);
    expect(
      SfmTokens.light.lerp(SfmTokens.dark, 0.5).success,
      Color.lerp(SfmTokens.light.success, SfmTokens.dark.success, 0.5),
    );
    expect(SfmTokens.light.lerp(null, 0.5), SfmTokens.light);
  });

  testWidgets('the comparator takes half a percent of noise, not more', (tester) async {
    // Real I/O only inside runAsync: the test's clock is fake.
    final dir = Directory.systemTemp.createTempSync('sfm-golden');
    addTearDown(() => dir.deleteSync(recursive: true));
    Future<Uint8List> png(int changed) async {
      final recorder = PictureRecorder();
      final canvas = Canvas(recorder)
        ..drawRect(const Rect.fromLTWH(0, 0, 20, 20), Paint()..color = const Color(0xFF3550DC));
      for (var i = 0; i < changed; i++) {
        canvas.drawRect(
          Rect.fromLTWH(i.toDouble(), 0, 1, 1),
          Paint()..color = const Color(0xFFFFFFFF),
        );
      }
      final image = await recorder.endRecording().toImage(20, 20);
      final bytes = await image.toByteData(format: ImageByteFormat.png);
      return bytes!.buffer.asUint8List();
    }

    await tester.runAsync(() async {
      File('${dir.path}/golden.png').writeAsBytesSync(await png(0));
      final comparator = TolerantGoldenComparator(Uri.file('${dir.path}/a_test.dart'));
      final golden = Uri.parse('golden.png');
      expect(await comparator.compare(await png(0), golden), isTrue);
      expect(await comparator.compare(await png(2), golden), isTrue); // 2 of 400 pixels: 0.5 %
      await expectLater(comparator.compare(await png(3), golden), throwsA(isA<FlutterError>()));
      final lenient = TolerantGoldenComparator(
        Uri.file('${dir.path}/a_test.dart'),
        tolerance: 0.01,
      );
      expect(await lenient.compare(await png(3), golden), isTrue);
    });
  });
}
