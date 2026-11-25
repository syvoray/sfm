// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_core/platform.dart';
import 'package:sfm_core/sfm_core.dart';

void main() {
  test('isLocalAddress classifies hosts', () {
    const local = [
      '192.168.1.10',
      '10.0.0.5',
      '172.16.0.1',
      '172.31.255.255',
      '127.0.0.1',
      '169.254.10.20',
      '100.64.0.1',
      '100.127.255.254',
      '::1',
      'fd12:3456::1',
      'fe80::1',
      '::ffff:192.168.0.2',
      'nas',
      'localhost',
      'nas.local',
      'NAS.LOCAL.',
      'files.lan',
      'nas.home.arpa',
      'box.internal',
    ];
    const public = [
      '8.8.8.8',
      '172.32.0.1',
      '100.128.0.1',
      '203.0.113.5',
      '2001:db8::1',
      '::ffff:8.8.8.8',
      'example.com',
      'nas.example.com',
      'local.example.com',
      'lan.example.org',
    ];
    for (final host in local) {
      expect(isLocalAddress(host), isTrue, reason: host);
    }
    for (final host in public) {
      expect(isLocalAddress(host), isFalse, reason: host);
    }
  });

  test('parseServerAddress builds a base URL and refuses http to public hosts', () {
    expect(
      parseServerAddress(' nas.local:8080 ', https: false).toString(),
      'http://nas.local:8080',
    );
    expect(
      parseServerAddress('https://files.example.com/', https: false).toString(),
      'https://files.example.com',
    );
    expect(parseServerAddress('192.168.1.10', https: true).toString(), 'https://192.168.1.10');
    Matcher failure(ConnectionProblem p) =>
        throwsA(isA<ConnectionFailure>().having((f) => f.problem, 'problem', p));
    expect(
      () => parseServerAddress('203.0.113.5:8080', https: false),
      failure(ConnectionProblem.httpNotAllowed),
    );
    expect(
      () => parseServerAddress('http://example.com', https: true),
      failure(ConnectionProblem.httpNotAllowed),
    );
    expect(
      () => parseServerAddress('files.example.com/sfm', https: true),
      failure(ConnectionProblem.invalidAddress),
    );
    expect(() => parseServerAddress('', https: true), failure(ConnectionProblem.invalidAddress));
    expect(
      () => parseServerAddress('nas.local:99999', https: false),
      failure(ConnectionProblem.invalidAddress),
    );
  });

  test('versionAtLeast compares numerically', () {
    expect(versionAtLeast('0.1.0', '0.1.0'), isTrue);
    expect(versionAtLeast('0.1.0', '0.2.0'), isFalse);
    expect(versionAtLeast('1.10.0', '1.9.3'), isTrue);
    expect(versionAtLeast('0.1.0-dev+abc', '0.1.0'), isTrue);
  });

  test('near misses of local names and ranges are public', () {
    const public = ['nas.glocal', 'files.mylan', '::ff00:c0a8:2', 'fec0::1', '169.255.0.1'];
    for (final host in public) {
      expect(isLocalAddress(host), isFalse, reason: host);
    }
  });

  test('schemes are read in any case and only http and https are taken', () {
    expect(
      parseServerAddress('HTTPS://Files.Example.com', https: false).toString(),
      'https://files.example.com',
    );
    expect(parseServerAddress('[fd00::5]:8443', https: false).toString(), 'http://[fd00::5]:8443');
    expect(
      () => parseServerAddress('ftp://nas.local', https: false),
      throwsA(
        isA<ConnectionFailure>().having(
          (f) => f.problem,
          'problem',
          ConnectionProblem.invalidAddress,
        ),
      ),
    );
    expect(versionAtLeast('1.2.3-rc.4', '1.2.3'), isTrue); // the suffix is no fourth number
    expect(versionAtLeast('1.2', '1.2.0'), isTrue);
  });

  test('the device name falls back to the platform', () {
    expect(deviceNameFor(' pixel-8 ', SfmPlatform.android), 'pixel-8');
    expect(deviceNameFor('localhost', SfmPlatform.android), 'android');
    expect(deviceNameFor('', SfmPlatform.linux), 'linux');
  });
}
