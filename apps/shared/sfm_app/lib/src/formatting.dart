// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:intl/intl.dart';

const _units = ['KB', 'MB', 'GB', 'TB', 'PB'];

/// 1024-based, one decimal from KB up: 1536 is "1.5 KB" in en and "1,5 KB" in pt.
String formatBytes(int bytes, String locale) {
  if (bytes < 1024) {
    return '$bytes B';
  }
  var value = bytes / 1024;
  var unit = 0;
  while (value >= 1024 && unit < _units.length - 1) {
    value /= 1024;
    unit++;
  }
  return '${NumberFormat('0.0', locale).format(value)} ${_units[unit]}';
}

/// The date and time in the device's zone, as the locale writes them.
String formatDateTime(DateTime time, String locale) =>
    DateFormat.yMMMd(locale).add_Hm().format(time.toLocal());
