// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:io';
import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_api/wav.dart';
import 'package:sfm_app/src/l10n/sfm_localizations.dart';
import 'package:sfm_app/src/notes/note_card.dart';
import 'package:sfm_app/src/notes/pending_recordings.dart';
import 'package:sfm_app/src/notes/voice_composer.dart';
import 'package:sfm_app/src/router.dart';
import 'package:sfm_app/src/screens/error_messages.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/testing.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../support/harness.dart';

/// The fake server's adapter, except that a POST waits for [hold] when one is set.
class _HeldPosts implements HttpClientAdapter {
  _HeldPosts(this._inner);

  final HttpClientAdapter _inner;
  Completer<void>? hold;

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    if (options.method == 'POST') {
      await hold?.future;
    }
    return _inner.fetch(options, requestStream, cancelFuture);
  }

  @override
  void close({bool force = false}) => _inner.close(force: force);
}

void main() {
  late AppHarness h;
  late FakeNode file;
  late FakeVoiceRecorder recorder;
  late FakeVoicePlayer player;

  Future<void> open(
    WidgetTester tester, {
    FakeVoiceRecorder? withRecorder,
    bool live = false,
    String query = '',
  }) async {
    recorder = withRecorder ?? FakeVoiceRecorder();
    player = FakeVoicePlayer();
    h.liveEvents = live;
    await h.pump(
      tester,
      location: '/file/${file.id}?tab=notes$query',
      size: const Size(1440, 900),
      extra: [
        voiceRecorderFactoryProvider.overrideWithValue(() => recorder),
        voicePlayerFactoryProvider.overrideWithValue(() => player),
        recordingsDirectoryProvider.overrideWith((ref) async => h.dir),
      ],
    );
  }

  Future<void> realAsync(WidgetTester tester, Future<void> Function() body) async {
    await tester.runAsync(body);
    await tester.pumpAndSettle();
  }

  Future<void> waitFor(bool Function() condition) async {
    for (var i = 0; i < 200 && !condition(); i++) {
      await Future<void>.delayed(const Duration(milliseconds: 10));
    }
    expect(condition(), isTrue);
  }

  /// Records two seconds and stops; returns once the upload got its answer (the screen is pumped
  /// afterwards).
  Future<void> recordAndSend(WidgetTester tester) async {
    final posts = h.server.count('POST', '/v1/files/${file.id}/notes');
    await tester.tap(find.byKey(const Key('sfm.recorder.record')));
    await tester.pump();
    await tester.pump(const Duration(seconds: 2));
    await realAsync(tester, () async {
      await tester.tap(find.byKey(const Key('sfm.recorder.stop')));
      await waitFor(() => h.server.count('POST', '/v1/files/${file.id}/notes') > posts);
      await Future<void>.delayed(const Duration(milliseconds: 20));
    });
  }

  Future<void> setUpFile(WidgetTester tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    file = h.server.seedFile(h.account!, h.account!.rootId, 'contrato.pdf', [
      1,
    ], mime: 'application/pdf');
  }

  testWidgets('a text note is added and notes are listed oldest first', (tester) async {
    await setUpFile(tester);
    await tester.runAsync(() => h.api().notes.addText(file.id, 'primeira'));
    h.server.advance(const Duration(seconds: 1));
    await open(tester);
    await tester.enterText(find.byKey(const Key('notes.text')), 'segunda');
    await tester.tap(find.byKey(const Key('notes.send')));
    await tester.pumpAndSettle();
    expect(
      tester.getTopLeft(find.text('primeira')).dy,
      lessThan(tester.getTopLeft(find.text('segunda')).dy),
    );
    expect(h.server.notesOf(file.id).map((n) => n.text), ['primeira', 'segunda']);
  });

  testWidgets(
    'one tap records with a live waveform, and the note shows transcribing until note.updated',
    (tester) async {
      await setUpFile(tester);
      await open(tester, live: true);
      await tester.tap(find.byKey(const Key('sfm.recorder.record')));
      await tester.pump();
      await tester.pump(const Duration(seconds: 2));
      expect(find.text('0:02'), findsOneWidget);
      expect(
        find.descendant(of: find.byType(SfmAudioRecorder), matching: find.byType(SfmWaveform)),
        findsOneWidget,
      );
      expect(recorder.startedPath, startsWith(h.dir.path));
      final reads = h.server.count('GET', '/v1/files/${file.id}/notes');
      await realAsync(tester, () async {
        await tester.tap(find.byKey(const Key('sfm.recorder.stop')));
        // Done on this side too: the list is read again once the recording is kept.
        await waitFor(() => h.server.count('GET', '/v1/files/${file.id}/notes') > reads);
      });
      expect(find.text('Transcribing…'), findsOneWidget);
      h.server.finishTranscription(
        h.server.notesOf(file.id).single.id,
        'esse é o contrato do apartamento',
      );
      await tester.pump(const Duration(milliseconds: 50));
      await tester.pumpAndSettle();
      expect(find.text('esse é o contrato do apartamento'), findsOneWidget);
      expect(find.text('Transcribing…'), findsNothing);
    },
  );

  testWidgets('a refused microphone explains how to allow it', (tester) async {
    await setUpFile(tester);
    h.platform.microphoneAllowed = false;
    await open(tester);
    await tester.tap(find.byKey(const Key('sfm.recorder.record')));
    await tester.pumpAndSettle();
    expect(find.textContaining("SFM can't use the microphone"), findsOneWidget);
    expect(recorder.startedPath, isNull);
  });

  testWidgets('a recorder that cannot start shows why and goes back to the start', (tester) async {
    await setUpFile(tester);
    await open(tester, withRecorder: FakeVoiceRecorder(startError: 'No input device'));
    await tester.tap(find.byKey(const Key('sfm.recorder.record')));
    await tester.pumpAndSettle();
    expect(find.text('The microphone did not start: No input device'), findsOneWidget);
    expect(find.byKey(const Key('sfm.recorder.record')), findsOneWidget);
  });

  testWidgets('recording stops by itself at the limit the server announces', (tester) async {
    await setUpFile(tester);
    h.server.maxNoteDurationMs =
        120000; // announced as limits.note_max_duration_ms (contract §4.14)
    await open(tester);
    await tester.tap(find.byKey(const Key('sfm.recorder.record')));
    await tester.pump();
    await tester.pump(const Duration(minutes: 2));
    await tester.pump();
    expect(recorder.stopped, isTrue);
    expect(
      find.text('The recording reached the maximum length (2:00) and was stopped.'),
      findsOneWidget,
    );
  });

  testWidgets('a voice note that fails to upload keeps the recording and sends it again', (
    tester,
  ) async {
    await setUpFile(tester);
    h.server.failNext(
      'POST',
      '/v1/files/${file.id}/notes',
      FakeResponse.problem(503, 'unavailable'),
    );
    await open(tester);
    await recordAndSend(tester);
    expect(find.byKey(const Key('notes.retry')), findsOneWidget);
    expect(h.server.notesOf(file.id), isEmpty);
    expect(File(recorder.startedPath!).existsSync(), isTrue);
    // Sent again or discarded before another one: the microphone waits.
    expect(
      tester.widget<IconButton>(find.byKey(const Key('sfm.recorder.record'))).onPressed,
      isNull,
    );
    await realAsync(tester, () async {
      await tester.tap(find.byKey(const Key('notes.retry')));
      await waitFor(() => h.server.notesOf(file.id).isNotEmpty);
    });
    expect(h.server.notesOf(file.id).single.kind, 'voice');
    expect(find.byKey(const Key('notes.retry')), findsNothing);
  });

  testWidgets('a recording that could not be sent is still offered after a look at another tab', (
    tester,
  ) async {
    await setUpFile(tester);
    h.server.failNext(
      'POST',
      '/v1/files/${file.id}/notes',
      FakeResponse.problem(503, 'unavailable'),
    );
    await open(tester);
    await recordAndSend(tester);
    final kept = recorder.startedPath!;
    await tester.tap(find.text('Preview'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Notes'));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('notes.retry')), findsOneWidget);
    expect(File(kept).existsSync(), isTrue);
    await tester.tap(find.byKey(const Key('notes.discard')));
    await tester.pump();
    expect(find.byKey(const Key('notes.retry')), findsNothing);
    expect(
      tester.widget<IconButton>(find.byKey(const Key('sfm.recorder.record'))).onPressed,
      isNotNull,
    );
  });

  testWidgets('a double tap on record starts one clock, not two', (tester) async {
    await setUpFile(tester);
    h.server.maxNoteDurationMs = 3000;
    await open(tester);
    // The second tap lands while the first start awaits the permission, the folder and the
    // recorder.
    await tester.tap(find.byKey(const Key('sfm.recorder.record')));
    await tester.tap(find.byKey(const Key('sfm.recorder.record')));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    final reads = h.server.count('GET', '/v1/files/${file.id}/notes');
    await realAsync(tester, () async {
      await tester.tap(find.byKey(const Key('sfm.recorder.stop')));
      await waitFor(() => h.server.count('GET', '/v1/files/${file.id}/notes') > reads);
    });
    // Nothing records any more: three seconds later no clock reaches the limit.
    await tester.pump(const Duration(seconds: 3));
    expect(find.textContaining('reached the maximum length'), findsNothing);
  });

  testWidgets('sending a recording again hides its notice until the answer', (tester) async {
    await setUpFile(tester);
    final held = _HeldPosts(h.server.adapter());
    h.adapter = held;
    h.server.failNext(
      'POST',
      '/v1/files/${file.id}/notes',
      FakeResponse.problem(503, 'unavailable'),
    );
    await open(tester);
    await recordAndSend(tester);
    held.hold = Completer<void>();
    await tester.runAsync(() async {
      await tester.tap(find.byKey(const Key('notes.retry')));
      await Future<void>.delayed(const Duration(milliseconds: 20));
    });
    await tester.pump();
    // On its way: Send again would send it twice.
    expect(find.byKey(const Key('notes.retry')), findsNothing);
    final reads = h.server.count('GET', '/v1/files/${file.id}/notes');
    await realAsync(tester, () async {
      held.hold!.complete();
      await waitFor(() => h.server.count('GET', '/v1/files/${file.id}/notes') > reads);
    });
    expect(h.server.notesOf(file.id).single.kind, 'voice');
  });

  test('a pending recording belongs to one account', () {
    expect(pendingRecordingKey('ana', 'f1'), isNot(pendingRecordingKey('bia', 'f1')));
    expect(pendingRecordingKey('ana', 'f1'), isNot(pendingRecordingKey('ana', 'f2')));
  });

  testWidgets('a voice note plays from its local copy and seeks on the waveform', (tester) async {
    await setUpFile(tester);
    await open(tester);
    await recordAndSend(tester);
    final id = h.server.notesOf(file.id).single.id;
    await realAsync(tester, () async {
      await tester.tap(find.byKey(Key('note.$id.play')));
      await waitFor(() => player.playing);
    });
    expect(player.openedPath, isNotNull);
    expect(h.server.count('GET', '/v1/notes/$id/audio'), 0);
    player.emitDuration(const Duration(seconds: 2));
    await tester.pump();
    final waveform = find.byKey(Key('note.$id.waveform'));
    await tester.tapAt(tester.getTopLeft(waveform) + Offset(tester.getSize(waveform).width / 2, 8));
    await tester.pump();
    expect(player.seeks.single.inMilliseconds, closeTo(1000, 60));
  });

  testWidgets('the author corrects the transcript', (tester) async {
    await setUpFile(tester);
    final path = (File('${h.dir.path}/memo.wav')..writeAsBytesSync(sineWav())).path;
    late ApiNote note;
    await tester.runAsync(() async => note = await h.api().notes.addVoice(file.id, path));
    h.server.finishTranscription(note.id, 'esse é o contato');
    await open(tester);
    await tester.tap(
      find.descendant(
        of: find.byKey(Key('note.${note.id}')),
        matching: find.byKey(const Key('sfm.transcript.edit')),
      ),
    );
    await tester.pumpAndSettle();
    await tester.enterText(find.byKey(const Key('sfm.transcript.field')), 'esse é o contrato');
    await tester.tap(find.text('Save'));
    await tester.pumpAndSettle();
    expect(h.server.note(note.id)!.text, 'esse é o contrato');
  });

  testWidgets('without a speech model the note says it has no transcription', (tester) async {
    await setUpFile(tester);
    h.server.asrBound = false;
    await open(tester);
    await recordAndSend(tester);
    expect(find.textContaining('No transcription: no speech model is set up.'), findsOneWidget);
  });

  testWidgets('deleting a note asks first', (tester) async {
    await setUpFile(tester);
    final note = (await tester.runAsync(() => h.api().notes.addText(file.id, 'apagar')))!;
    await open(tester);
    for (final answer in ['Cancel', 'Delete']) {
      await tester.tap(find.byKey(Key('note.${note.id}.menu')));
      await tester.pumpAndSettle();
      await tester.tap(find.text('Delete').last);
      await tester.pumpAndSettle();
      expect(find.text('Delete this note?'), findsOneWidget);
      await tester.tap(find.text(answer).last);
      await tester.pumpAndSettle();
    }
    expect(h.server.notesOf(file.id), isEmpty);
    expect(find.text('apagar'), findsNothing);
  });

  testWidgets('a link to a note opens the notes tab with the note highlighted', (tester) async {
    await setUpFile(tester);
    final note = (await tester.runAsync(
      () => h.api().notes.addText(file.id, 'lembrar de renegociar o reajuste'),
    ))!;
    await open(tester, query: '&note=${note.id}');
    expect(tester.widget<NoteCard>(find.byKey(Key('note.${note.id}'))).highlighted, isTrue);
    final card = find.descendant(
      of: find.byKey(Key('note.${note.id}')),
      matching: find.byType(Card),
    );
    expect(
      tester.widget<Card>(card).color,
      Theme.of(tester.element(card)).colorScheme.primaryContainer,
    );
  });

  testWidgets('a note far down the list is brought into view', (tester) async {
    await setUpFile(tester);
    late ApiNote last;
    await tester.runAsync(() async {
      for (var i = 0; i < 15; i++) {
        last = await h.api().notes.addText(file.id, 'nota $i');
      }
    });
    await open(tester, query: '&note=${last.id}');
    expect(tester.getRect(find.byKey(Key('note.${last.id}'))).bottom, lessThan(900));
  });

  testWidgets('an empty note is not sent, and a typed note is edited from its menu', (
    tester,
  ) async {
    await setUpFile(tester);
    await tester.runAsync(() => h.api().notes.addText(file.id, 'rascunho'));
    await open(tester);
    await tester.enterText(find.byKey(const Key('notes.text')), '   ');
    await tester.tap(find.byKey(const Key('notes.send')));
    await tester.pumpAndSettle();
    expect(find.text('Type something first.'), findsOneWidget);
    expect(h.server.count('POST', '/v1/files/${file.id}/notes'), 1); // the seeded one only
    final id = h.server.notesOf(file.id).single.id;
    await tester.tap(find.byKey(Key('note.$id.menu')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Edit').last);
    await tester.pumpAndSettle();
    expect(
      tester.widget<TextField>(find.byKey(const Key('note.editField'))).controller!.text,
      'rascunho',
    );
    await tester.enterText(find.byKey(const Key('note.editField')), 'versão final');
    await tester.tap(find.text('Save').last);
    await tester.pumpAndSettle();
    expect(h.server.note(id)!.text, 'versão final');
    expect(find.text('versão final'), findsOneWidget);
  });

  testWidgets('a voice note has no Edit in its menu, and a failed transcription says so', (
    tester,
  ) async {
    await setUpFile(tester);
    final path = (File('${h.dir.path}/memo.wav')..writeAsBytesSync(sineWav())).path;
    late ApiNote note;
    await tester.runAsync(() async => note = await h.api().notes.addVoice(file.id, path));
    h.server.failTranscription(note.id);
    await open(tester);
    expect(find.text('The transcription failed.'), findsOneWidget);
    expect(find.byKey(const Key('sfm.transcript.edit')), findsNothing); // nothing to correct
    await tester.tap(find.byKey(Key('note.${note.id}.menu')));
    await tester.pumpAndSettle();
    expect((find.text('Delete').evaluate().length, find.text('Edit').evaluate().length), (1, 0));
  });

  testWidgets('canceling a recording sends nothing, and leaving while recording lets it all go', (
    tester,
  ) async {
    await setUpFile(tester);
    await open(tester);
    expect(find.text('No notes yet. Type one or record your voice.'), findsOneWidget);
    await tester.tap(find.byKey(const Key('sfm.recorder.record')));
    await tester.pump();
    await tester.pump(const Duration(seconds: 1));
    await tester.tap(find.byKey(const Key('sfm.recorder.cancel')));
    await tester.pumpAndSettle();
    expect((recorder.canceled, h.server.count('POST', '/v1/files/${file.id}/notes')), (true, 0));
    expect(find.byKey(const Key('sfm.recorder.record')), findsOneWidget);
    await tester.tap(find.byKey(const Key('sfm.recorder.record')));
    await tester.pump();
    // Another place in the same branch: the file and its tab go away, with the clock and the
    // recorder (a clock left running would fail the test at its end).
    tester.container().read(routerProvider).go('/browse/root');
    await tester.pumpAndSettle();
    expect(recorder.disposed, isTrue);
  });

  testWidgets('a failed upload says why and can be discarded, which deletes the recording', (
    tester,
  ) async {
    await setUpFile(tester);
    h.server.failNext(
      'POST',
      '/v1/files/${file.id}/notes',
      FakeResponse.problem(422, 'audio_unreadable'),
    );
    await open(tester);
    await recordAndSend(tester);
    expect(
      find.text('The recording was not sent: The server could not read the recording.'),
      findsOneWidget,
    );
    await realAsync(tester, () async {
      await tester.tap(find.byKey(const Key('notes.discard')));
      await waitFor(() => !File(recorder.startedPath!).existsSync());
    });
    expect(find.byKey(const Key('notes.retry')), findsNothing);
    expect(h.server.notesOf(file.id), isEmpty);
  });

  testWidgets('a voice note pauses, follows its position, starts over at the end and draws the '
      'levels of its copy', (tester) async {
    await setUpFile(tester);
    await open(tester);
    await recordAndSend(tester);
    expect(File(recorder.startedPath!).existsSync(), isFalse); // sent: the cache has its copy
    final id = h.server.notesOf(file.id).single.id;
    final waveform = find.byKey(Key('note.$id.waveform'));
    await realAsync(tester, () async {
      await tester.tap(find.byKey(Key('note.$id.play')));
      await waitFor(() => player.playing);
      await Future<void>.delayed(const Duration(milliseconds: 300)); // the levels, off this isolate
    });
    expect(tester.widget<SfmWaveform>(waveform).levels, isNotEmpty);
    // The card listens in the zone where play was tapped (real), so its events need real time.
    await realAsync(tester, () async {
      // The player's length wins over the one the server announced (2 s).
      player
        ..emitDuration(const Duration(seconds: 4))
        ..emitPosition(const Duration(seconds: 1));
      await Future<void>.delayed(const Duration(milliseconds: 10));
    });
    expect(tester.widget<SfmWaveform>(waveform).progress, 0.25);
    await tester.tap(find.byKey(Key('note.$id.play')));
    await tester.pump();
    expect((player.playing, find.byTooltip('Play').evaluate().length), (false, 1));
    await realAsync(tester, () async {
      player.complete();
      await Future<void>.delayed(const Duration(milliseconds: 10));
    });
    expect(tester.widget<SfmWaveform>(waveform).progress, 0);
  });

  testWidgets('the live waveform keeps the last 64 levels', (tester) async {
    await setUpFile(tester);
    await open(
      tester,
      withRecorder: FakeVoiceRecorder(levelsToEmit: [for (var i = 0; i < 70; i++) i / 100]),
    );
    await tester.tap(find.byKey(const Key('sfm.recorder.record')));
    await tester.pump();
    final levels = tester
        .widget<SfmWaveform>(
          find.descendant(of: find.byType(SfmAudioRecorder), matching: find.byType(SfmWaveform)),
        )
        .levels;
    expect((levels.length, levels.first, levels.last), (64, 0.06, 0.69));
    await tester.tap(find.byKey(const Key('sfm.recorder.cancel')));
    await tester.pumpAndSettle();
  });

  test('note errors have their own words', () {
    final en = lookupSfmLocalizations(const Locale('en'));
    String text(String code) =>
        noteErrorText(en, SfmApiException(SfmErrorKind.invalid, status: 422, code: code));
    expect(
      [
        for (final code in [
          'recording_too_long',
          'audio_unreadable',
          'audio_too_large',
          'note_too_long',
          'empty_note',
        ])
          text(code),
      ],
      [
        'The recording is longer than the server accepts.',
        'The server could not read the recording.',
        'The recording is larger than the server accepts.',
        'The note is too long.',
        'Type something first.',
      ],
    );
    final other = SfmApiException(SfmErrorKind.invalid, status: 422, code: 'invalid_language');
    expect(noteErrorText(en, other), messageForError(en, other));
  });
}
