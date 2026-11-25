// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_app/src/l10n/sfm_localizations.dart';
import 'package:sfm_app/src/screens/error_messages.dart';
import 'package:sfm_core/sfm_core.dart';

void main() {
  final l10n = lookupSfmLocalizations(const Locale('en'));
  String of(String? code, SfmErrorKind kind, {Duration? retryAfter}) =>
      messageForError(l10n, SfmApiException(kind, code: code, retryAfter: retryAfter));

  test('known server codes have their own text', () {
    expect(of('invalid_credentials', SfmErrorKind.unauthenticated), 'Wrong email or password.');
    expect(of('account_disabled', SfmErrorKind.unauthenticated), 'This account is disabled.');
    expect(
      of('setup_done', SfmErrorKind.conflict),
      'This server already has an administrator. Sign in instead.',
    );
    expect(of('invalid_email', SfmErrorKind.invalid), 'Enter a valid email.');
    expect(
      of('invalid_password', SfmErrorKind.invalid),
      'The password needs at least 8 characters.',
    );
    expect(of('invalid_name', SfmErrorKind.invalid), 'Enter a name.');
  });

  test('rate limiting says how long to wait, rounded up, and 60 s without Retry-After', () {
    const wait = Duration(milliseconds: 5200);
    expect(
      of('rate_limited', SfmErrorKind.rateLimited, retryAfter: wait),
      'Too many attempts. Try again in 6 s.',
    );
    expect(of('rate_limited', SfmErrorKind.rateLimited), 'Too many attempts. Try again in 60 s.');
    expect(
      of(null, SfmErrorKind.rateLimited, retryAfter: const Duration(seconds: 3)),
      'Too many attempts. Try again in 3 s.',
    );
  });

  test('other errors: transient ones are network trouble, the rest generic', () {
    expect(of(null, SfmErrorKind.network), "Can't reach the server.");
    expect(of('internal', SfmErrorKind.server), "Can't reach the server.");
    expect(of('forbidden', SfmErrorKind.forbidden), 'Something went wrong.');
    expect(messageForError(l10n, StateError('a bug')), 'Something went wrong.');
    expect(
      messageForError(l10n, const ConnectionFailure(ConnectionProblem.notSfm)),
      'This address does not answer as an SFM server.',
    );
  });

  test('every connection problem has its text', () {
    String of(ConnectionProblem p, [String? version]) =>
        messageForConnection(l10n, ConnectionFailure(p, minimumVersion: version));
    expect(of(ConnectionProblem.invalidAddress), 'Enter an address such as nas.local:8080.');
    expect(
      of(ConnectionProblem.httpNotAllowed),
      'Plain HTTP is only accepted for addresses on your local network. Use HTTPS.',
    );
    expect(of(ConnectionProblem.unreachable), "Can't reach this address.");
    expect(of(ConnectionProblem.notSfm), 'This address does not answer as an SFM server.');
    expect(
      of(ConnectionProblem.appTooOld, '9.0.0'),
      'This server needs version 9.0.0 of the app or newer.',
    );
  });
}
