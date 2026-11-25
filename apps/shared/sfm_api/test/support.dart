// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/testing.dart';
import 'package:test/test.dart';

/// An SfmApi that talks to the fake server in memory, on the fake's clock.
SfmApi apiFor(SfmFakeServer server, TokenStore store) => SfmApi(
  baseUrl: Uri.parse('http://fake.test'),
  tokens: store,
  adapter: server.adapter(),
  now: () => server.now,
);

/// Signs in as the admin that SfmFakeServer.seedAdmin creates by default.
Future<void> signIn(SfmApi api) => api.auth.login(
  email: 'admin@example.com',
  password: SfmFakeServer.defaultPassword,
  deviceName: 'test',
  platform: ApiPlatform.linux,
);

/// An SfmApiException of kind, and of code when one is given.
Matcher apiError(SfmErrorKind kind, [String? code]) => isA<SfmApiException>()
    .having((e) => e.kind, 'kind', kind)
    .having((e) => e.code, 'code', code ?? anything);

/// Polls until condition holds, failing after two seconds.
Future<void> until(bool Function() condition) async {
  for (var i = 0; i < 400; i++) {
    if (condition()) {
      return;
    }
    await Future<void>.delayed(const Duration(milliseconds: 5));
  }
  fail('condition not met within 2 s');
}
