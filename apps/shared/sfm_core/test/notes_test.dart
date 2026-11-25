// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_api/wav.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_core/testing.dart';

import 'support.dart';

/// A device whose storage is full: copying a recording into the downloads cache fails.
class _FullDisk extends MemoryLocalCache {
  _FullDisk(Directory dir) : super(downloadsDir: dir);

  @override
  Future<String> downloadTarget(
    String serverId,
    String fileId,
    String versionId,
    String fileName,
  ) async => '/nonexistent-sfm-test/downloads/$fileName'; // File.copy to it throws, as ENOSPC would
}

void main() {
  late CoreHarness h;
  late FakeAccount admin;
  late ProviderContainer c;
  late FakeNode file;
  setUp(() async {
    h = await CoreHarness.create();
    admin = h.server.seedAdmin();
    h.server.features = ['files', 'ai', 'ingestion'];
    c = h.container();
    await signedIn(c);
    file = h.server.seedFile(admin, admin.rootId, 'contrato.pdf', [1], mime: 'application/pdf');
  });
  tearDown(() => h.dispose());

  String recording(String name, {Duration length = const Duration(seconds: 2)}) =>
      (File('${h.dir.path}/$name')..writeAsBytesSync(sineWav(duration: length))).path;

  test('notes are listed oldest first and kept for offline use', () async {
    final repo = c.read(notesRepositoryProvider);
    await repo.addText(file.id, 'primeira');
    h.server.advance(const Duration(seconds: 1));
    await repo.addText(file.id, 'segunda');
    expect((await repo.list(file.id)).map((n) => n.text), ['primeira', 'segunda']);
    h.server.offline = true;
    final offline = h.container();
    await offline.read(serverConnectionProvider.future); // the repositories need the server
    expect((await offline.read(notesRepositoryProvider).list(file.id)).map((n) => n.text), [
      'primeira',
      'segunda',
    ]);
  });

  test('a voice note is uploaded, kept on the device and drawn from its samples', () async {
    final repo = c.read(notesRepositoryProvider);
    final note = await repo.addVoice(file.id, recording('memo.wav'));
    expect(
      (note.isVoice, note.transcriptStatus, note.duration),
      (true, SfmTranscriptStatus.pending, const Duration(seconds: 2)),
    );
    final local = await repo.localAudio(note);
    expect(File(local).readAsBytesSync(), File('${h.dir.path}/memo.wav').readAsBytesSync());
    expect(h.server.count('GET', '/v1/notes/${note.id}/audio'), 0);
    final peaks = (await repo.waveform(local))!;
    expect(peaks, hasLength(48));
    expect(peaks, everyElement(closeTo(0.5, 0.01)));
    expect(
      await repo.waveform((File('${h.dir.path}/x.bin')..writeAsBytesSync([1, 2, 3])).path),
      isNull,
    );
  });

  test('a voice note the server stored is not a failed upload when its local copy fails', () async {
    // The composer offers Send again on a failure, which would store the note twice.
    final serverId = c.read(serverConnectionProvider).value!.current!.id;
    final repo = NotesRepository(
      api: c.read(apiProvider)!,
      cache: _FullDisk(h.dir),
      serverId: serverId,
    );
    final note = await repo.addVoice(file.id, recording('memo.wav'));
    expect(h.server.notesOf(file.id).single.id, note.id);
  });

  test('a recording made on another device is downloaded once', () async {
    final other = c.read(apiProvider)!;
    final sent = noteFromApi(
      await other.notes.addVoice(file.id, recording('elsewhere.wav')),
      other.baseUrl,
    );
    final repo = c.read(notesRepositoryProvider);
    final first = await repo.localAudio(sent);
    final second = await repo.localAudio(sent);
    expect(first, second);
    expect(h.server.count('GET', '/v1/notes/${sent.id}/audio'), 1);
  });

  test('the notes of a file refresh on note.updated for that file only', () async {
    final other = h.server.seedFile(admin, admin.rootId, 'outro.pdf', [1], mime: 'application/pdf');
    c.listen(fileNotesProvider(file.id), (_, _) {});
    await c.read(fileNotesProvider(file.id).future);
    await until(() => h.server.openEventStreams == 1);
    final note = await c.read(notesRepositoryProvider).addVoice(file.id, recording('memo.wav'));
    await until(() => c.read(fileNotesProvider(file.id)).value?.length == 1);
    h.server.finishTranscription(note.id, 'esse é o contrato do apartamento');
    await until(
      () =>
          c.read(fileNotesProvider(file.id)).value?.single.transcriptStatus ==
          SfmTranscriptStatus.done,
    );
    expect(
      c.read(fileNotesProvider(file.id)).value!.single.text,
      'esse é o contrato do apartamento',
    );
    final before = h.server.count('GET', '/v1/files/${file.id}/notes');
    await c.read(notesRepositoryProvider).addText(other.id, 'nada a ver');
    await Future<void>.delayed(const Duration(milliseconds: 50));
    expect(h.server.count('GET', '/v1/files/${file.id}/notes'), before);
  });

  test('the voice note limit is the one the server announces, else 10 minutes', () {
    const announced = SfmServerInfo(
      name: 'SFM',
      version: '0.1.0',
      instanceId: 'i',
      minClientVersion: '0.1.0',
      features: {'files', 'ingestion'},
      noteMaxDuration: Duration(minutes: 2),
    );
    expect(voiceNoteLimit(announced), const Duration(minutes: 2));
    expect(voiceNoteLimit(null), maxVoiceNoteDuration);
  });

  test(
    'the fake recorder writes a WAV of its length and the fake player records what it is told',
    () async {
      final recorder = FakeVoiceRecorder(length: const Duration(seconds: 3));
      final levels = recorder.levels.take(3).toList();
      await recorder.start('${h.dir.path}/fake.wav');
      expect(await levels, [0.2, 0.9, 0.4]);
      final path = (await recorder.stop())!;
      expect(wavDuration(File(path).readAsBytesSync()), const Duration(seconds: 3));
      final player = FakeVoicePlayer();
      await player.open(path);
      await player.play();
      await player.seek(const Duration(seconds: 1));
      expect((player.openedPath, player.playing), (path, true));
      expect(player.seeks, [const Duration(seconds: 1)]);
    },
  );
}
