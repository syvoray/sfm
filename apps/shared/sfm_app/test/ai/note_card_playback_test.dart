// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/wav.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/testing.dart';

import '../support/harness.dart';

void main() {
  testWidgets('a voice note whose download failed once plays when tapped again', (tester) async {
    final h = await AppHarness.create(tester, features: aiFeatures);
    final file = h.server.seedFile(h.account!, h.account!.rootId, 'contrato.pdf', [
      1,
    ], mime: 'application/pdf');
    final path = (File('${h.dir.path}/memo.wav')..writeAsBytesSync(sineWav())).path;
    late ApiNote note;
    // A note recorded on another device: this one has no copy of its recording yet.
    await tester.runAsync(() async => note = await h.api().notes.addVoice(file.id, path));
    final audio = '/v1/notes/${note.id}/audio';
    // The network drops for a moment: the waveform's download and the first play both fail.
    h.server
      ..dropNext('GET', audio)
      ..dropNext('GET', audio);
    final player = FakeVoicePlayer();
    await h.pump(
      tester,
      location: '/file/${file.id}?tab=notes',
      size: const Size(1440, 900),
      extra: [
        voiceRecorderFactoryProvider.overrideWithValue(FakeVoiceRecorder.new),
        voicePlayerFactoryProvider.overrideWithValue(() => player),
        recordingsDirectoryProvider.overrideWith((ref) async => h.dir),
      ],
    );
    await h.waitFor(tester, () => h.server.count('GET', audio) >= 1);

    Future<void> tapPlay() async {
      final before = h.server.count('GET', audio);
      await tester.tap(find.byKey(Key('note.${note.id}.play')));
      for (var i = 0; i < 30 && h.server.count('GET', audio) == before; i++) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 20)));
        await tester.pump(const Duration(milliseconds: 50));
      }
      for (var i = 0; i < 10; i++) {
        await tester.runAsync(() => Future<void>.delayed(const Duration(milliseconds: 20)));
        await tester.pump(const Duration(milliseconds: 50));
      }
    }

    await tapPlay(); // fails: the SnackBar says why
    expect(player.openedPath, isNull);
    await tester.pump(const Duration(seconds: 5)); // the SnackBar goes
    await tester.pumpAndSettle();

    await tapPlay(); // the network is back
    expect(
      player.openedPath,
      isNotNull,
      reason: 'the second tap must open the recording, not resume a player without a source',
    );
  });
}
