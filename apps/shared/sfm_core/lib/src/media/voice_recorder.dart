// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter/services.dart';
import 'package:record/record.dart';

import '../models.dart';

/// Spec §11 (SFM_NOTE_MAX_DURATION's default).
const Duration maxVoiceNoteDuration = Duration(minutes: 10);

/// The longest voice note the server accepts: its limits.note_max_duration_ms (contract §4.14),
/// else maxVoiceNoteDuration.
Duration voiceNoteLimit(SfmServerInfo? info) => info?.noteMaxDuration ?? maxVoiceNoteDuration;

class VoiceRecorderException implements Exception {
  const VoiceRecorderException(this.message);

  final String message;

  @override
  String toString() => 'VoiceRecorderException($message)';
}

/// What records voice notes; the permission is PlatformServices' (ensureMicrophonePermission),
/// never asked here.
abstract interface class VoiceRecorder {
  /// Records a mono 16 kHz 16-bit WAV to path. VoiceRecorderException when the device cannot
  /// record.
  Future<void> start(String path);

  /// The input level in 0..1, every 100 ms while recording.
  Stream<double> get levels;

  /// Stops; the finished file's path, or null when nothing was recorded.
  Future<String?> stop();

  /// Stops and deletes the file.
  Future<void> cancel();

  Future<void> dispose();
}

/// -60 dBFS and below → 0; 0 dBFS → 1; linear in between.
double levelFromDbfs(double dbfs) => ((dbfs + 60) / 60).clamp(0.0, 1.0);

/// A VoiceRecorder over the record package.
class RecordVoiceRecorder implements VoiceRecorder {
  RecordVoiceRecorder([AudioRecorder? recorder]) : _recorder = recorder ?? AudioRecorder();

  static const RecordConfig config = RecordConfig(
    encoder: AudioEncoder.wav,
    sampleRate: 16000,
    numChannels: 1,
  );

  final AudioRecorder _recorder;

  @override
  late final Stream<double> levels = _recorder
      .onAmplitudeChanged(const Duration(milliseconds: 100))
      .map((a) => levelFromDbfs(a.current));

  @override
  Future<void> start(String path) async {
    try {
      await _recorder.start(config, path: path);
    } on PlatformException catch (e) {
      throw VoiceRecorderException(e.message ?? e.code);
    }
  }

  @override
  Future<String?> stop() => _recorder.stop();

  @override
  Future<void> cancel() => _recorder.cancel();

  @override
  Future<void> dispose() => _recorder.dispose();
}
