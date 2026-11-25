// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_ui/sfm_ui.dart';

final _levels = [for (var i = 0; i < 40; i++) 0.15 + 0.8 * ((i * 37) % 23) / 22];

class _AiComponentsSheet extends StatelessWidget {
  const _AiComponentsSheet();
  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.all(SfmTokens.space4),
    child: Column(
      crossAxisAlignment: CrossAxisAlignment.start,
      spacing: SfmTokens.space4,
      children: [
        const Wrap(
          spacing: SfmTokens.space2,
          children: [
            SfmAiOriginBadge(origin: SfmAiOrigin.local, label: 'AI: local · vLLM'),
            SfmAiOriginBadge(origin: SfmAiOrigin.external, label: 'AI: external · OpenRouter'),
            SfmAiOriginBadge(
              origin: SfmAiOrigin.mixed,
              label: 'AI: local and external',
              attention: true,
            ),
            SfmAiOriginBadge(origin: SfmAiOrigin.off, label: 'AI: off'),
          ],
        ),
        SizedBox(width: 320, child: SfmWaveform(levels: _levels, progress: 0.4)),
        SfmAudioRecorder(
          phase: SfmRecorderPhase.recording,
          elapsedText: '0:42',
          levels: _levels,
          onStart: () {},
          onStop: () {},
          onCancel: () {},
          recordLabel: 'Record a voice note',
          stopLabel: 'Send',
          cancelLabel: 'Discard',
        ),
        const SfmTranscriptView(
          text: '',
          statusText: 'Transcribing…',
          busy: true,
          editLabel: 'Edit',
          saveLabel: 'Save',
          cancelLabel: 'Cancel',
        ),
        SfmTranscriptView(
          text: 'This is the contract of the beach apartment.',
          onSave: (_) async {},
          editLabel: 'Edit',
          saveLabel: 'Save',
          cancelLabel: 'Cancel',
        ),
        SfmStreamedText(
          text:
              'The rent is adjusted every year by the IGP-M [1], as the inspection video says [2].',
          citations: const {1, 2},
          citationBuilder: (context, n) =>
              SfmCitationChip(number: n, tooltip: 'source $n', onPressed: () {}),
        ),
      ],
    ),
  );
}

void main() {
  for (final (name, theme) in [('light', SfmTheme.light()), ('dark', SfmTheme.dark())]) {
    testWidgets('AI components in the $name theme', (tester) async {
      tester.view.physicalSize = const Size(800, 900);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      await tester.pumpWidget(
        MaterialApp(
          debugShowCheckedModeBanner: false,
          theme: theme,
          home: const Scaffold(body: _AiComponentsSheet()),
        ),
      );
      await tester.pumpAndSettle();
      await expectLater(
        find.byType(_AiComponentsSheet),
        matchesGoldenFile('goldens/ai_components_$name.png'),
      );
    });
  }
}
