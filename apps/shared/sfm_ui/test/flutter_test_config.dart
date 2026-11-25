// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors
import 'dart:async';

import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_ui/testing.dart';

Future<void> testExecutable(FutureOr<void> Function() testMain) async {
  final current = goldenFileComparator;
  if (current is LocalFileComparator) {
    goldenFileComparator = TolerantGoldenComparator(
      current.basedir.resolve('flutter_test_config.dart'),
    );
  }
  await testMain();
}
