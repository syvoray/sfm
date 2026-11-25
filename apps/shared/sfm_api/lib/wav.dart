// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// 16-bit PCM WAV in pure Dart: a test tone, the length of a recording and the peaks of its
/// waveform (the fake server, the smoke tool and sfm_core use it).
library;

export 'src/wav.dart' show sineWav, wavDuration, wavPeaks;
