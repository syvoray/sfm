// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_test/flutter_test.dart';
import 'package:intl/date_symbol_data_local.dart';
import 'package:sfm_app/src/formatting.dart';

void main() {
  test('sizes are 1024-based with one decimal and the locale separator', () {
    expect([0, 1023, 1024, 1536, 1048576, 53687091200].map((b) => formatBytes(b, 'en')), [
      '0 B',
      '1023 B',
      '1.0 KB',
      '1.5 KB',
      '1.0 MB',
      '50.0 GB',
    ]);
    expect(formatBytes(1536, 'pt'), '1,5 KB');
  });

  test('dates are shown in the device zone, as the locale writes them', () async {
    await initializeDateFormatting();
    final local = DateTime(2026, 3, 4, 15, 30);
    expect(formatDateTime(local, 'en'), 'Mar 4, 2026 15:30');
    expect(formatDateTime(local, 'pt'), '4 de mar. de 2026 15:30');
    expect(formatDateTime(local.toUtc(), 'en'), 'Mar 4, 2026 15:30');
  });
}
