// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:convert';
import 'dart:typed_data';

import 'package:sfm_api/wav.dart';
import 'package:test/test.dart';

void main() {
  test('sineWav writes a mono 16-bit PCM WAV of the asked length', () {
    final wav = sineWav(duration: const Duration(milliseconds: 1500));
    expect(
      (String.fromCharCodes(wav.sublist(0, 4)), String.fromCharCodes(wav.sublist(8, 12))),
      ('RIFF', 'WAVE'),
    );
    expect(wav.length, 44 + 48000); // 1.5 s * 16000 samples * 2 bytes
    expect(wavDuration(wav), const Duration(milliseconds: 1500));
  });

  test('peaks follow the amplitude and other chunks are skipped', () {
    expect(wavPeaks(sineWav(amplitude: 0.5), buckets: 4), everyElement(closeTo(0.5, 0.01)));
    final wav = sineWav(amplitude: 0.25);
    // A LIST chunk between "fmt " and "data", as some recorders write: 'LIST', size 4, 'INFO'.
    final list = [...'LIST'.codeUnits, 4, 0, 0, 0, ...'INFO'.codeUnits];
    final withList = Uint8List.fromList([...wav.sublist(0, 36), ...list, ...wav.sublist(36)]);
    ByteData.sublistView(withList).setUint32(4, withList.length - 8, Endian.little);
    expect(wavDuration(withList), const Duration(seconds: 1));
    expect(wavPeaks(withList, buckets: 2), everyElement(closeTo(0.25, 0.01)));
  });

  test('a chunk of odd length is padded to an even one', () {
    final wav = sineWav(amplitude: 0.25);
    // A 3-byte chunk and its pad byte between "fmt " and "data".
    final odd = [...'junk'.codeUnits, 3, 0, 0, 0, 1, 2, 3, 0];
    final withOdd = Uint8List.fromList([...wav.sublist(0, 36), ...odd, ...wav.sublist(36)]);
    ByteData.sublistView(withOdd).setUint32(4, withOdd.length - 8, Endian.little);
    expect(wavDuration(withOdd), const Duration(seconds: 1));
  });

  test('anything that is not a 16-bit PCM WAV gives null', () {
    expect(wavPeaks(List.filled(100, 7)), isNull);
    expect(wavDuration(utf8.encode('RIFF....WAVEjunk')), isNull);
    final eightBit = sineWav();
    ByteData.sublistView(eightBit).setUint16(34, 8, Endian.little); // bits per sample
    expect(wavPeaks(eightBit), isNull);
    expect(wavDuration(sineWav().sublist(0, 60)), isNull); // the data chunk runs past the end
  });
}
