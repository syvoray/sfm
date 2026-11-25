// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:math';
import 'dart:typed_data';

/// A mono 16-bit PCM WAV of a sine tone.
Uint8List sineWav({
  Duration duration = const Duration(seconds: 1),
  int sampleRate = 16000,
  double frequency = 440,
  double amplitude = 0.5,
}) {
  final samples = duration.inMicroseconds * sampleRate ~/ Duration.microsecondsPerSecond;
  final bytes = ByteData(44 + samples * 2);
  void text(int at, String s) {
    for (var i = 0; i < s.length; i++) {
      bytes.setUint8(at + i, s.codeUnitAt(i));
    }
  }

  text(0, 'RIFF');
  bytes.setUint32(4, 36 + samples * 2, Endian.little);
  text(8, 'WAVE');
  text(12, 'fmt ');
  bytes
    ..setUint32(16, 16, Endian.little) // the size of the fmt chunk
    ..setUint16(20, 1, Endian.little) // PCM
    ..setUint16(22, 1, Endian.little) // mono
    ..setUint32(24, sampleRate, Endian.little)
    ..setUint32(28, sampleRate * 2, Endian.little) // byte rate
    ..setUint16(32, 2, Endian.little) // block align
    ..setUint16(34, 16, Endian.little); // bits per sample
  text(36, 'data');
  bytes.setUint32(40, samples * 2, Endian.little);
  for (var n = 0; n < samples; n++) {
    final value = (amplitude * 32767 * sin(2 * pi * frequency * n / sampleRate)).round();
    bytes.setInt16(44 + n * 2, value, Endian.little);
  }
  return bytes.buffer.asUint8List();
}

/// The length of a 16-bit PCM WAV from its "fmt " and "data" chunks (other chunks skipped); null
/// when the bytes are not one.
Duration? wavDuration(List<int> bytes) {
  final wav = _Wav.read(bytes);
  if (wav == null) {
    return null;
  }
  final frames = wav.dataLength ~/ wav.blockAlign;
  return Duration(microseconds: frames * Duration.microsecondsPerSecond ~/ wav.sampleRate);
}

/// The peak of each of [buckets] equal slices of the samples, in 0..1 (|sample| / 32768, channels
/// mixed by max); null when the bytes are not a 16-bit PCM WAV.
List<double>? wavPeaks(List<int> bytes, {int buckets = 48}) {
  final wav = _Wav.read(bytes);
  if (wav == null || buckets < 1) {
    return null;
  }
  final data = ByteData.sublistView(Uint8List.fromList(bytes));
  final frames = wav.dataLength ~/ wav.blockAlign;
  final peaks = List<double>.filled(buckets, 0);
  for (var f = 0; f < frames; f++) {
    final bucket = f * buckets ~/ frames;
    for (var c = 0; c < wav.channels; c++) {
      final sample = data.getInt16(wav.dataStart + f * wav.blockAlign + c * 2, Endian.little);
      final level = sample.abs() / 32768;
      if (level > peaks[bucket]) {
        peaks[bucket] = level;
      }
    }
  }
  return peaks;
}

/// Where the samples of a 16-bit PCM WAV are, and how they are laid out.
class _Wav {
  _Wav({
    required this.channels,
    required this.sampleRate,
    required this.dataStart,
    required this.dataLength,
  });

  final int channels;
  final int sampleRate;
  final int dataStart;
  final int dataLength;

  int get blockAlign => channels * 2;

  /// Walks the chunks from byte 12 (an id of 4 bytes, a little-endian size, a body padded to 2
  /// bytes); a "fmt " of PCM at 16 bits must come before "data".
  static _Wav? read(List<int> bytes) {
    if (bytes.length < 12) {
      return null;
    }
    final data = ByteData.sublistView(Uint8List.fromList(bytes));
    String id(int at) => String.fromCharCodes(bytes.sublist(at, at + 4));
    if (id(0) != 'RIFF' || id(8) != 'WAVE') {
      return null;
    }
    int? channels;
    int? sampleRate;
    var at = 12;
    while (at + 8 <= bytes.length) {
      final chunk = id(at);
      final size = data.getUint32(at + 4, Endian.little);
      final body = at + 8;
      if (body + size > bytes.length) {
        return null; // a chunk past the end
      }
      if (chunk == 'fmt ') {
        if (size < 16 ||
            data.getUint16(body, Endian.little) != 1 ||
            data.getUint16(body + 14, Endian.little) != 16) {
          return null; // not PCM, or not 16 bits
        }
        channels = data.getUint16(body + 2, Endian.little);
        sampleRate = data.getUint32(body + 4, Endian.little);
      } else if (chunk == 'data') {
        if (channels == null || channels == 0 || sampleRate == null || sampleRate == 0) {
          return null; // no format before the samples
        }
        return _Wav(channels: channels, sampleRate: sampleRate, dataStart: body, dataLength: size);
      }
      at = body + size + size % 2;
    }
    return null;
  }
}
