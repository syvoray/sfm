// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:io';

import 'package:sfm_api/wav.dart';

import '../media/voice_player.dart';
import '../media/voice_recorder.dart';

/// A VoiceRecorder for tests: no microphone, a sine tone of [length] when it stops.
class FakeVoiceRecorder implements VoiceRecorder {
  FakeVoiceRecorder({
    this.levelsToEmit = const [0.2, 0.9, 0.4],
    this.startError,
    this.length = const Duration(seconds: 2),
  });

  /// Emitted on levels right after start.
  final List<double> levelsToEmit;

  /// start() throws VoiceRecorderException(startError).
  final String? startError;

  /// stop() writes sineWav(duration: length) to the path.
  final Duration length;

  String? startedPath;
  bool stopped = false;
  bool canceled = false;
  bool disposed = false;

  final StreamController<double> _levels = StreamController.broadcast();

  @override
  Stream<double> get levels => _levels.stream;

  @override
  Future<void> start(String path) async {
    if (startError case final message?) {
      throw VoiceRecorderException(message);
    }
    startedPath = path;
    levelsToEmit.forEach(_levels.add);
  }

  @override
  Future<String?> stop() async {
    final path = startedPath;
    if (path == null || stopped || canceled) {
      return null;
    }
    stopped = true;
    await File(path).writeAsBytes(sineWav(duration: length));
    return path;
  }

  @override
  Future<void> cancel() async {
    canceled = true;
    final path = startedPath;
    if (path != null && File(path).existsSync()) {
      await File(path).delete();
    }
  }

  @override
  Future<void> dispose() async {
    disposed = true;
    await _levels.close();
  }
}

/// A VoicePlayer for tests: records what it is told; tests play the player's events.
class FakeVoicePlayer implements VoicePlayer {
  String? openedPath;
  bool playing = false;
  final List<Duration> seeks = [];
  bool disposed = false;

  final StreamController<Duration> _positions = StreamController.broadcast();
  final StreamController<Duration> _durations = StreamController.broadcast();
  final StreamController<void> _completions = StreamController.broadcast();

  void emitPosition(Duration position) => _positions.add(position);
  void emitDuration(Duration duration) => _durations.add(duration);

  void complete() {
    playing = false;
    _completions.add(null);
  }

  @override
  Future<void> open(String path) async => openedPath = path;

  @override
  Future<void> play() async => playing = true;

  @override
  Future<void> pause() async => playing = false;

  @override
  Future<void> seek(Duration position) async => seeks.add(position);

  @override
  Stream<Duration> get positions => _positions.stream;

  @override
  Stream<Duration> get durations => _durations.stream;

  @override
  Stream<void> get completions => _completions.stream;

  @override
  Future<void> dispose() async {
    disposed = true;
    await Future.wait([_positions.close(), _durations.close(), _completions.close()]);
  }
}
