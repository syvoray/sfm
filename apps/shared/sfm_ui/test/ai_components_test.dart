// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_ui/sfm_ui.dart';

Future<void> pumpIn(WidgetTester tester, Widget child, {ThemeData? theme}) async {
  tester.view.physicalSize = const Size(390, 844);
  tester.view.devicePixelRatio = 1;
  addTearDown(tester.view.reset);
  await tester.pumpWidget(
    MaterialApp(
      theme: theme ?? SfmTheme.light(),
      home: Scaffold(body: Center(child: child)),
    ),
  );
}

void main() {
  testWidgets('the origin badge shows its label, icon and attention dot, and reports the tap', (
    tester,
  ) async {
    var tapped = false;
    await pumpIn(
      tester,
      Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          SfmAiOriginBadge(
            origin: SfmAiOrigin.local,
            label: 'AI: local · Local AI',
            tooltip: 'Where the AI runs',
            onPressed: () => tapped = true,
          ),
          const SfmAiOriginBadge(
            origin: SfmAiOrigin.external,
            label: 'AI: external · OpenRouter',
            attention: true,
          ),
        ],
      ),
    );
    expect(find.byIcon(Icons.lan_outlined), findsOneWidget);
    expect(find.byIcon(Icons.cloud_outlined), findsOneWidget);
    expect(find.byKey(const Key('sfm.aiOrigin.attention')), findsOneWidget);
    expect(find.byTooltip('Where the AI runs'), findsOneWidget);
    await tester.tap(find.text('AI: local · Local AI'));
    expect(tapped, isTrue);
  });

  test('levels are resampled to the bars that fit', () {
    expect(resampleLevels([0.1, 0.9, 0.3, 0.4], 2), [0.9, 0.4]);
    expect(resampleLevels([0.5], 3), [0.5, 0.5, 0.5]);
    expect(resampleLevels(const [], 4), [0.0, 0.0, 0.0, 0.0]);
  });

  testWidgets('the waveform reports where it was tapped as a fraction', (tester) async {
    double? seek;
    await pumpIn(
      tester,
      SizedBox(
        width: 200,
        child: SfmWaveform(levels: const [0.2, 0.8, 0.5], progress: 0.5, onSeek: (f) => seek = f),
      ),
    );
    await tester.tapAt(tester.getTopLeft(find.byType(SfmWaveform)) + const Offset(150, 16));
    expect(seek, closeTo(0.75, 0.01));
  });

  testWidgets(
    'the recorder starts with one tap, then stops or cancels, and shows a still state when busy',
    (tester) async {
      final calls = <String>[];
      Widget recorder(SfmRecorderPhase phase) => SfmAudioRecorder(
        phase: phase,
        elapsedText: '0:42',
        levels: const [0.3, 0.6],
        onStart: () => calls.add('start'),
        onStop: () => calls.add('stop'),
        onCancel: () => calls.add('cancel'),
        recordLabel: 'Record a voice note',
        stopLabel: 'Send',
        cancelLabel: 'Discard',
      );
      await pumpIn(tester, recorder(SfmRecorderPhase.idle));
      expect(find.byTooltip('Record a voice note'), findsOneWidget);
      await tester.tap(find.byKey(const Key('sfm.recorder.record')));
      await pumpIn(tester, recorder(SfmRecorderPhase.recording));
      expect(find.text('0:42'), findsOneWidget);
      expect(find.byType(SfmWaveform), findsOneWidget);
      await tester.tap(find.byKey(const Key('sfm.recorder.stop')));
      await tester.tap(find.byKey(const Key('sfm.recorder.cancel')));
      expect(calls, ['start', 'stop', 'cancel']);
      await pumpIn(tester, recorder(SfmRecorderPhase.busy));
      expect(find.byIcon(Icons.hourglass_top), findsOneWidget);
      expect(find.byKey(const Key('sfm.recorder.stop')), findsNothing);
      await pumpIn(
        tester,
        SfmAudioRecorder(
          phase: SfmRecorderPhase.busy,
          elapsedText: '0:42',
          levels: const [],
          progress: 0.5,
          recordLabel: 'Record a voice note',
          stopLabel: 'Send',
          cancelLabel: 'Discard',
        ),
      );
      expect(
        tester.widget<LinearProgressIndicator>(find.byType(LinearProgressIndicator)).value,
        0.5,
      );
    },
  );

  testWidgets('the transcript shows its state, then saves trimmed text and never a blank one', (
    tester,
  ) async {
    final saved = <String>[];
    await pumpIn(
      tester,
      const SfmTranscriptView(
        text: '',
        statusText: 'Transcribing…',
        busy: true,
        editLabel: 'Edit',
        saveLabel: 'Save',
        cancelLabel: 'Cancel',
      ),
    );
    expect(find.text('Transcribing…'), findsOneWidget);
    expect(find.byIcon(Icons.hourglass_top), findsOneWidget);
    expect(find.byKey(const Key('sfm.transcript.edit')), findsNothing);
    await pumpIn(
      tester,
      SfmTranscriptView(
        text: 'esse é o contrato',
        onSave: (t) async => saved.add(t),
        editLabel: 'Edit',
        saveLabel: 'Save',
        cancelLabel: 'Cancel',
      ),
    );
    for (final typed in ['  esse é o contrato do apê  ', '   ']) {
      await tester.tap(find.byKey(const Key('sfm.transcript.edit')));
      await tester.pump();
      await tester.enterText(find.byKey(const Key('sfm.transcript.field')), typed);
      await tester.tap(find.text('Save'));
      await tester.pumpAndSettle();
    }
    expect(saved, ['esse é o contrato do apê']);
  });

  test('a marker becomes a citation only when every number in it is one', () {
    expect(
      splitCitations('O reajuste segue o IGP-M [1]. Veja [1, 3] e [7]. arr[0] [1-3]', {1, 3}),
      const [
        SfmPlainPiece('O reajuste segue o IGP-M '),
        SfmCitationPiece([1]),
        SfmPlainPiece('. Veja '),
        SfmCitationPiece([1, 3]),
        SfmPlainPiece(' e [7]. arr[0] [1-3]'),
      ],
    );
    expect(splitCitations('Antes do fim [1].', const {}), const [
      SfmPlainPiece('Antes do fim [1].'),
    ]);
  });

  testWidgets('the streamed text draws citations with the builder and a caret while streaming', (
    tester,
  ) async {
    String plainOf() => tester
        .widget<RichText>(
          find.descendant(of: find.byType(SfmStreamedText), matching: find.byType(RichText)).first,
        )
        .text
        .toPlainText();
    await pumpIn(
      tester,
      SfmStreamedText(
        text: 'Segue o IGP-M [1].',
        streaming: true,
        citations: const {1},
        citationBuilder: (context, n) => SfmCitationChip(number: n, tooltip: 'contrato.pdf'),
      ),
    );
    expect(find.byKey(const Key('sfm.citation.1')), findsOneWidget);
    expect(plainOf(), startsWith('Segue o IGP-M '));
    expect(plainOf(), endsWith('▍'));
    await pumpIn(
      tester,
      SfmStreamedText(
        text: 'Segue o IGP-M [1].',
        citationBuilder: (context, n) => SfmCitationChip(number: n, tooltip: 'x'),
      ),
    );
    expect(find.byKey(const Key('sfm.citation.1')), findsNothing);
    expect(plainOf(), 'Segue o IGP-M [1].');
  });

  testWidgets('a citation chip shows its number and reports the tap', (tester) async {
    var tapped = 0;
    await pumpIn(
      tester,
      SfmCitationChip(number: 3, tooltip: 'vistoria.mp4 · 12:41', onPressed: () => tapped++),
    );
    expect(find.text('3'), findsOneWidget);
    expect(find.byTooltip('vistoria.mp4 · 12:41'), findsOneWidget);
    final context = tester.element(find.byType(SfmCitationChip));
    expect(
      tester
          .widget<Material>(
            find.descendant(of: find.byType(SfmCitationChip), matching: find.byType(Material)),
          )
          .color,
      toneColors(context, SfmTone.ai).$1,
    );
    await tester.tap(find.byKey(const Key('sfm.citation.3')));
    expect(tapped, 1);
  });

  testWidgets('each origin has its own tone and icon, and the attention dot is error-colored', (
    tester,
  ) async {
    await pumpIn(
      tester,
      Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          for (final origin in SfmAiOrigin.values)
            SfmAiOriginBadge(
              origin: origin,
              label: origin.name,
              attention: origin == SfmAiOrigin.off,
            ),
        ],
      ),
    );
    final context = tester.element(find.byType(SfmAiOriginBadge).first);
    Finder chip(String label) =>
        find.ancestor(of: find.text(label), matching: find.byType(RawChip));
    for (final (origin, icon, tone) in [
      (SfmAiOrigin.local, Icons.lan_outlined, SfmTone.success),
      (SfmAiOrigin.external, Icons.cloud_outlined, SfmTone.warning),
      (SfmAiOrigin.mixed, Icons.cloud_sync_outlined, SfmTone.warning),
      (SfmAiOrigin.off, Icons.cloud_off_outlined, SfmTone.neutral),
    ]) {
      expect(find.descendant(of: chip(origin.name), matching: find.byIcon(icon)), findsOneWidget);
      expect(
        tester.widget<RawChip>(chip(origin.name)).backgroundColor,
        toneColors(context, tone).$1,
      );
    }
    final dot = find.byKey(const Key('sfm.aiOrigin.attention'));
    expect(find.descendant(of: chip('off'), matching: dot), findsOneWidget);
    expect(tester.widget<Badge>(dot).backgroundColor, Theme.of(context).colorScheme.error);
    expect(find.byType(Tooltip), findsNothing);
  });

  testWidgets('dragging the waveform seeks within its ends; without onSeek it takes no gesture', (
    tester,
  ) async {
    final handle = tester.ensureSemantics();
    final seeks = <double>[];
    await pumpIn(
      tester,
      SizedBox(
        width: 200,
        child: SfmWaveform(
          levels: const [0.5],
          progress: 0.5,
          onSeek: seeks.add,
          semanticLabel: 'Voice note',
        ),
      ),
    );
    expect(tester.getSemantics(find.bySemanticsLabel('Voice note')).value, '50%');
    await tester.drag(find.byType(SfmWaveform), const Offset(300, 0));
    expect(seeks.last, 1.0);
    await tester.drag(find.byType(SfmWaveform), const Offset(-300, 0));
    expect(seeks.last, 0.0);
    await pumpIn(
      tester,
      const SizedBox(
        width: 200,
        child: SfmWaveform(levels: [0.5], progress: 1.5, semanticLabel: 'Voice note'),
      ),
    );
    expect(
      find.descendant(of: find.byType(SfmWaveform), matching: find.byType(GestureDetector)),
      findsNothing,
    );
    expect(tester.getSemantics(find.bySemanticsLabel('Voice note')).value, '100%');
    handle.dispose();
  });

  testWidgets('the recorder fits where its width is not bounded', (tester) async {
    await pumpIn(
      tester,
      SingleChildScrollView(
        scrollDirection: Axis.horizontal,
        child: SfmAudioRecorder(
          phase: SfmRecorderPhase.recording,
          elapsedText: '0:42',
          levels: const [0.3, 0.6],
          recordLabel: 'Record a voice note',
          stopLabel: 'Send',
          cancelLabel: 'Discard',
        ),
      ),
    );
    expect(tester.takeException(), isNull);
    expect(tester.getSize(find.byType(SfmWaveform)).width, 160);
  });

  testWidgets('cancel keeps the transcript; while saving the buttons wait, and a failed save '
      'keeps the field with what was typed', (tester) async {
    final saves = <String>[];
    final gate = Completer<void>();
    await pumpIn(
      tester,
      SfmTranscriptView(
        text: 'esse é o contrato',
        onSave: (t) async {
          saves.add(t);
          await gate.future;
          throw Exception('offline');
        },
        editLabel: 'Edit',
        saveLabel: 'Save',
        cancelLabel: 'Cancel',
      ),
    );
    final field = find.byKey(const Key('sfm.transcript.field'));
    String typed() => tester.widget<TextField>(field).controller!.text;
    VoidCallback? onSave() => tester.widget<FilledButton>(find.byType(FilledButton)).onPressed;
    VoidCallback? onCancel() => tester.widget<TextButton>(find.byType(TextButton)).onPressed;

    await tester.tap(find.byKey(const Key('sfm.transcript.edit')));
    await tester.pump();
    await tester.enterText(field, 'outro texto');
    await tester.tap(find.text('Cancel'));
    await tester.pump();
    expect((find.text('esse é o contrato').evaluate().length, field.evaluate().length), (1, 0));

    await tester.tap(find.byKey(const Key('sfm.transcript.edit')));
    await tester.pump();
    expect(typed(), 'esse é o contrato'); // what was canceled is gone
    await tester.enterText(field, '   ');
    await tester.pump();
    expect(onSave(), isNull);
    await tester.enterText(field, ' corrigido ');
    await tester.pump();
    expect(
      (tester.widget<TextField>(field).maxLines, tester.widget<TextField>(field).autofocus),
      (null, true),
    );
    await tester.tap(find.text('Save'));
    await tester.pump();
    expect(saves, ['corrigido']);
    expect(tester.widget<TextField>(field).readOnly, isTrue);
    expect((onSave(), onCancel()), (null, null));
    gate.complete();
    await tester.pumpAndSettle();
    expect(typed(), ' corrigido ');
    expect(onSave(), isNotNull);
    expect(onCancel(), isNotNull);
  });

  test('citations next to each other or at the ends leave no empty text', () {
    expect(splitCitations('[2][1] fim [1]', {1, 2}), const [
      SfmCitationPiece([2]),
      SfmCitationPiece([1]),
      SfmPlainPiece(' fim '),
      SfmCitationPiece([1]),
    ]);
    expect(splitCitations('[ 1] [1 ,2]', {1, 2}), const [
      SfmPlainPiece('[ 1] '),
      SfmCitationPiece([1, 2]),
    ]);
    expect(splitCitations('', {1}), isEmpty);
    expect(splitCitations('Veja [1, 7].', {1}), const [SfmPlainPiece('Veja [1, 7].')]);
  });

  test('pieces are equal by value', () {
    final text = 'a';
    final numbers = [1, 3];
    expect(
      (SfmPlainPiece(text) == SfmPlainPiece(text), SfmPlainPiece(text).hashCode),
      (true, SfmPlainPiece(text).hashCode),
    );
    expect(SfmPlainPiece(text) == SfmPlainPiece('$text!'), isFalse);
    final a = SfmCitationPiece(numbers);
    final b = SfmCitationPiece(List.of(numbers));
    expect((a == b, a.hashCode == b.hashCode), (true, true));
    expect(a == SfmCitationPiece(numbers.reversed.toList()), isFalse);
    expect(SfmPlainPiece('1') == SfmCitationPiece(numbers.take(1).toList()), isFalse);
  });

  testWidgets('a marker of several numbers draws one widget per number, each taking its tap', (
    tester,
  ) async {
    final opened = <int>[];
    await pumpIn(
      tester,
      SfmStreamedText(
        text: 'Veja [1, 3].',
        streaming: true,
        citations: const {1, 3},
        style: const TextStyle(fontSize: 20),
        citationBuilder: (context, n) =>
            SfmCitationChip(number: n, tooltip: 'fonte $n', onPressed: () => opened.add(n)),
      ),
    );
    expect(find.byType(SfmCitationChip), findsNWidgets(2));
    await tester.tap(find.byKey(const Key('sfm.citation.3')));
    await tester.tap(find.byKey(const Key('sfm.citation.1')));
    expect(opened, [3, 1]);
    final rich = tester.widget<RichText>(
      find.descendant(of: find.byType(SfmStreamedText), matching: find.byType(RichText)).first,
    );
    final answer = (rich.text as TextSpan).children!.single as TextSpan;
    expect(answer.style?.fontSize, 20);
    expect(
      [for (final span in answer.children!.whereType<WidgetSpan>()) span.alignment],
      [PlaceholderAlignment.middle, PlaceholderAlignment.middle],
    );
    final context = tester.element(find.byType(SfmStreamedText));
    expect((answer.children!.last as TextSpan).style?.color, Theme.of(context).colorScheme.primary);
    expect(
      find.descendant(of: find.byType(SfmStreamedText), matching: find.byType(SelectionArea)),
      findsOneWidget,
    );
  });

  test('levels spread over more bars and fold into fewer by the max of each slice', () {
    expect(resampleLevels([0.2, 0.8], 4), [0.2, 0.2, 0.8, 0.8]);
    expect(resampleLevels([0.1, 0.9, 0.3, 0.4, 0.2], 2), [0.9, 0.4]);
    expect(resampleLevels([0.1, 0.9], 0), isEmpty);
  });

  testWidgets('bars are rounded, centered, at least 2 px tall, and played up to the progress', (
    tester,
  ) async {
    // 8 px hold (8 + 2) ~/ (3 + 2) = 2 bars.
    await pumpIn(
      tester,
      const SizedBox(width: 8, child: SfmWaveform(levels: [0.0, 1.0], progress: 0.5)),
    );
    final scheme = SfmTheme.light().colorScheme;
    RRect bar(double left, double top, double height) =>
        RRect.fromRectAndRadius(Rect.fromLTWH(left, top, 3, height), const Radius.circular(1.5));
    expect(
      find.descendant(of: find.byType(SfmWaveform), matching: find.byType(CustomPaint)),
      paints
        ..clipRect(rect: const Rect.fromLTRB(4, 0, 8, 32))
        ..rrect(rrect: bar(0, 15, 2), color: scheme.onSurfaceVariant)
        ..rrect(rrect: bar(5, 0, 32), color: scheme.onSurfaceVariant)
        ..clipRect(rect: const Rect.fromLTRB(0, 0, 4, 32))
        ..rrect(rrect: bar(0, 15, 2), color: scheme.primary)
        ..rrect(rrect: bar(5, 0, 32), color: scheme.primary),
    );
    await pumpIn(tester, const SizedBox(width: 8, child: SfmWaveform(levels: [0.0, 1.0])));
    expect(
      find.descendant(of: find.byType(SfmWaveform), matching: find.byType(CustomPaint)),
      paintsExactlyCountTimes(#clipRect, 1), // nothing played, nothing drawn in primary
    );
  });

  testWidgets('the waveform repaints when what it draws changes, and only then', (tester) async {
    CustomPainter painter() => tester
        .widget<CustomPaint>(
          find.descendant(of: find.byType(SfmWaveform), matching: find.byType(CustomPaint)),
        )
        .painter!;
    Future<CustomPainter> paint(
      List<double> levels, {
      double progress = 0.2,
      double barWidth = 3,
      double gap = 2,
      ThemeData? theme,
    }) async {
      await pumpIn(
        tester,
        SizedBox(
          width: 200,
          child: SfmWaveform(levels: levels, progress: progress, barWidth: barWidth, gap: gap),
        ),
        theme: theme,
      );
      await tester.pumpAndSettle(); // MaterialApp animates a change of theme
      return painter();
    }

    final light = SfmTheme.light();
    ThemeData withScheme(ColorScheme scheme) => light.copyWith(colorScheme: scheme);
    final first = await paint([0.5, 0.7]);
    expect((await paint([0.5, 0.7])).shouldRepaint(first), isFalse);
    // Each change alone; a slightly wider bar or gap keeps the 40 bars of 200 px.
    for (final changed in [
      await paint([0.5, 0.6]),
      await paint([0.5, 0.7], progress: 0.8),
      await paint([0.5, 0.7], barWidth: 3.01),
      await paint([0.5, 0.7], gap: 2.01),
      await paint([0.5, 0.7], theme: withScheme(light.colorScheme.copyWith(primary: Colors.red))),
      await paint([
        0.5,
        0.7,
      ], theme: withScheme(light.colorScheme.copyWith(onSurfaceVariant: Colors.red))),
    ]) {
      expect(changed.shouldRepaint(first), isTrue);
    }
  });

  testWidgets('the red dot shows only while recording, and the live waveform says nothing', (
    tester,
  ) async {
    final handle = tester.ensureSemantics();
    final dot = find.byWidgetPredicate(
      (w) =>
          w is DecoratedBox &&
          w.decoration is ShapeDecoration &&
          (w.decoration as ShapeDecoration).shape is CircleBorder,
    );
    Widget recorder(SfmRecorderPhase phase) => SfmAudioRecorder(
      phase: phase,
      elapsedText: '0:42',
      levels: const [0.3, 0.6],
      recordLabel: 'Record a voice note',
      stopLabel: 'Send',
      cancelLabel: 'Discard',
    );
    final scheme = SfmTheme.light().colorScheme;
    Color? elapsedColor() => tester.widget<Text>(find.text('0:42')).style?.color;
    await pumpIn(tester, recorder(SfmRecorderPhase.recording));
    expect(dot, findsOneWidget);
    expect(find.semantics.byValue('100%'), findsNothing);
    expect(elapsedColor(), scheme.onSurface);
    await pumpIn(tester, recorder(SfmRecorderPhase.busy));
    expect(dot, findsNothing);
    expect(elapsedColor(), scheme.onSurfaceVariant); // the time stands still while it sends
    handle.dispose();
  });

  testWidgets('a status without busy has no hourglass, and a text wins over the status', (
    tester,
  ) async {
    Widget view(String text) => SfmTranscriptView(
      text: text,
      statusText: 'No transcription.',
      editLabel: 'Edit',
      saveLabel: 'Save',
      cancelLabel: 'Cancel',
    );
    await pumpIn(tester, view(''));
    expect(find.byIcon(Icons.hourglass_top), findsNothing);
    expect(find.text('No transcription.'), findsOneWidget);
    await pumpIn(tester, view('o reajuste anual'));
    expect(find.text('o reajuste anual'), findsOneWidget);
    expect(find.text('No transcription.'), findsNothing);
  });
}
