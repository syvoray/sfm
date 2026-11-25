// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:io';
import 'dart:typed_data';

const _localSuffixes = ['local', 'lan', 'home.arpa', 'internal'];

/// True when host is on the local network: IPv4 in 10/8, 172.16/12, 192.168/16, 127/8,
/// 169.254/16 or 100.64/10; IPv6 ::1, fc00::/7 or fe80::/10 (IPv4-mapped addresses use the IPv4
/// rule); single-label names; names under local, lan, home.arpa or internal. Case and a trailing
/// dot do not matter. The Apple platforms allow plain HTTP to all of these natively (P10), so the
/// rule fits inside theirs. Literals are read as they are: nothing is looked up in DNS.
bool isLocalAddress(String host) {
  var name = host.trim().toLowerCase();
  if (name.startsWith('[') && name.endsWith(']')) {
    name = name.substring(1, name.length - 1);
  }
  if (name.endsWith('.')) {
    name = name.substring(0, name.length - 1);
  }
  final address = InternetAddress.tryParse(name);
  if (address != null) {
    return _isLocalIp(address.rawAddress);
  }
  if (name.isEmpty) {
    return false;
  }
  return !name.contains('.') || _localSuffixes.any((suffix) => name.endsWith('.$suffix'));
}

bool _isLocalIp(Uint8List address) {
  var bytes = address;
  if (bytes.length == 16) {
    final mapped =
        bytes.sublist(0, 10).every((b) => b == 0) && bytes[10] == 0xFF && bytes[11] == 0xFF;
    if (!mapped) {
      final loopback = bytes.sublist(0, 15).every((b) => b == 0) && bytes[15] == 1;
      return loopback ||
          (bytes[0] & 0xFE) == 0xFC || // fc00::/7
          (bytes[0] == 0xFE && (bytes[1] & 0xC0) == 0x80); // fe80::/10
    }
    bytes = bytes.sublist(12);
  }
  final (a, b) = (bytes[0], bytes[1]);
  return a == 10 ||
      a == 127 ||
      (a == 172 && b >= 16 && b <= 31) ||
      (a == 192 && b == 168) ||
      (a == 169 && b == 254) ||
      (a == 100 && b >= 64 && b <= 127);
}
