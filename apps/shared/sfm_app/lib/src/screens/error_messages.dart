// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_core/sfm_core.dart';

import '../l10n/sfm_localizations.dart';

/// Why a server cannot be added, in words.
String messageForConnection(SfmLocalizations l10n, ConnectionFailure failure) =>
    switch (failure.problem) {
      ConnectionProblem.invalidAddress => l10n.connectInvalidAddress,
      ConnectionProblem.httpNotAllowed => l10n.connectHttpRefused,
      ConnectionProblem.unreachable => l10n.connectUnreachable,
      ConnectionProblem.notSfm => l10n.connectNotSfm,
      ConnectionProblem.appTooOld => l10n.connectAppTooOld(failure.minimumVersion ?? ''),
    };

/// The one place that turns errors into text. Known server codes get their own text; transient
/// errors get errorNetwork; anything else errorGeneric.
String messageForError(SfmLocalizations l10n, Object error) {
  if (error is ConnectionFailure) {
    return messageForConnection(l10n, error);
  }
  if (error is! SfmApiException) {
    return l10n.errorGeneric;
  }
  return switch (error.code) {
    'invalid_credentials' => l10n.loginInvalid,
    'account_disabled' => l10n.loginDisabled,
    'setup_done' => l10n.setupDone,
    'invalid_email' => l10n.errorInvalidEmail,
    'invalid_password' => l10n.errorInvalidPassword,
    'invalid_name' => l10n.errorInvalidName,
    'name_conflict' => l10n.errorNameConflict,
    'last_admin' => l10n.adminLastAdmin,
    'email_taken' => l10n.adminEmailTaken,
    _ when error.code == 'rate_limited' || error.kind == SfmErrorKind.rateLimited =>
      l10n.loginRateLimited(_seconds(error.retryAfter)),
    _ => error.isTransient ? l10n.errorNetwork : l10n.errorGeneric,
  };
}

/// Whole seconds, rounded up; 60 when the server said nothing.
int _seconds(Duration? wait) =>
    wait == null ? 60 : (wait.inMicroseconds / Duration.microsecondsPerSecond).ceil();
