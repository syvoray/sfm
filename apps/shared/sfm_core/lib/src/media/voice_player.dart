// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:audioplayers/audioplayers.dart';

/// What plays voice notes.
abstract interface class VoicePlayer {
  /// A local file.
  Future<void> open(String path);
  Future<void> play();
  Future<void> pause();
  Future<void> seek(Duration position);
  Stream<Duration> get positions;
  Stream<Duration> get durations;
  Stream<void> get completions;
  Future<void> dispose();
}

/// A VoicePlayer over the audioplayers package.
class AudioplayersVoicePlayer implements VoicePlayer {
  AudioplayersVoicePlayer([AudioPlayer? player]) : _player = player ?? AudioPlayer();

  final AudioPlayer _player;

  @override
  Future<void> open(String path) => _player.setSourceDeviceFile(path, mimeType: 'audio/wav');

  @override
  Future<void> play() => _player.resume();

  @override
  Future<void> pause() => _player.pause();

  @override
  Future<void> seek(Duration position) => _player.seek(position);

  @override
  Stream<Duration> get positions => _player.onPositionChanged;

  @override
  Stream<Duration> get durations => _player.onDurationChanged;

  @override
  Stream<void> get completions => _player.onPlayerComplete;

  @override
  Future<void> dispose() => _player.dispose();
}
