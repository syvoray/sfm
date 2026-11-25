// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter/foundation.dart';
import 'package:flutter_test/flutter_test.dart';

/// LocalFileComparator that accepts up to [tolerance] of differing pixels, for antialiasing noise
/// between machines.
class TolerantGoldenComparator extends LocalFileComparator {
  TolerantGoldenComparator(super.testFile, {this.tolerance = 0.005});

  /// The share of pixels that may differ (0.005 is half a percent).
  final double tolerance;

  @override
  Future<bool> compare(Uint8List imageBytes, Uri golden) async {
    final result = await GoldenFileComparator.compareLists(
      imageBytes,
      await getGoldenBytes(golden),
    );
    if (result.passed || result.diffPercent <= tolerance) {
      result.dispose();
      return true;
    }
    final message = await generateFailureOutput(result, golden, basedir);
    result.dispose();
    throw FlutterError(message);
  }
}
