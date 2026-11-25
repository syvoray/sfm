// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';

import 'package:flutter/services.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:record/record.dart';
import 'package:record_platform_interface/record_platform_interface.dart';
import 'package:sfm_api/wav.dart';
import 'package:sfm_core/sfm_core.dart';

class _FakeRecordPlatform extends RecordPlatform {
  final calls = <String>[];
  RecordConfig? config;
  String? path;
  Object? startError;
  double amplitude = -30;

  @override
  Future<void> create(String recorderId) async => calls.add('create');
  @override
  Future<void> start(String recorderId, RecordConfig config, {required String path}) async {
    calls.add('start');
    if (startError case final error?) throw error;
    this.config = config;
    this.path = path;
    File(path).writeAsBytesSync(sineWav());
  }

  @override
  Future<String?> stop(String recorderId) async {
    calls.add('stop');
    return path;
  }

  @override
  Future<void> cancel(String recorderId) async {
    calls.add('cancel');
    File(path!).deleteSync();
  }

  @override
  Future<bool> isRecording(String recorderId) async =>
      path != null && !calls.contains('stop') && !calls.contains('cancel');
  @override
  Future<Amplitude> getAmplitude(String recorderId) async =>
      Amplitude(current: amplitude, max: amplitude);
  @override
  Future<void> dispose(String recorderId) async => calls.add('dispose');
  @override
  Stream<RecordState> onStateChanged(String recorderId) => const Stream.empty();
  // Every other member of the platform interface is unused here.
  @override
  dynamic noSuchMethod(Invocation invocation) => throw UnimplementedError('$invocation');
}

void main() {
  TestWidgetsFlutterBinding.ensureInitialized();
  late _FakeRecordPlatform platform;
  late Directory dir;
  setUp(() async {
    platform = _FakeRecordPlatform();
    RecordPlatform.instance = platform;
    dir = await Directory.systemTemp.createTemp('sfm-record');
  });
  tearDown(() => dir.delete(recursive: true));

  test('records a mono 16 kHz WAV to the given path', () async {
    final recorder = RecordVoiceRecorder();
    await recorder.start('${dir.path}/note.wav');
    expect(
      (platform.config!.encoder, platform.config!.sampleRate, platform.config!.numChannels),
      (AudioEncoder.wav, 16000, 1),
    );
    expect(await recorder.stop(), '${dir.path}/note.wav');
    expect(wavDuration(File('${dir.path}/note.wav').readAsBytesSync()), const Duration(seconds: 1));
    await recorder.dispose();
  });

  test('levels come from the amplitude, mapped from dBFS', () async {
    final recorder = RecordVoiceRecorder();
    await recorder.start('${dir.path}/note.wav');
    expect(await recorder.levels.first, closeTo(0.5, 0.001));
    await recorder.cancel();
    expect(
      (
        levelFromDbfs(-90),
        levelFromDbfs(-60),
        levelFromDbfs(-15),
        levelFromDbfs(0),
        levelFromDbfs(3),
      ),
      (0.0, 0.0, 0.75, 1.0, 1.0),
    );
  });

  test('start errors become VoiceRecorderException with the platform message', () async {
    platform.startError = PlatformException(code: 'record', message: 'No input device');
    await expectLater(
      RecordVoiceRecorder().start('${dir.path}/note.wav'),
      throwsA(isA<VoiceRecorderException>().having((e) => e.message, 'message', 'No input device')),
    );
  });

  test('cancel deletes the recording', () async {
    final recorder = RecordVoiceRecorder();
    await recorder.start('${dir.path}/note.wav');
    await recorder.cancel();
    expect(File('${dir.path}/note.wav').existsSync(), isFalse);
    expect(platform.calls, containsAllInOrder(['create', 'start', 'cancel']));
  });
}
