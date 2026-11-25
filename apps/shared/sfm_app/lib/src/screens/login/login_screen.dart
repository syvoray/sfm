// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../l10n/sfm_localizations.dart';
import '../../shell/status_area.dart';
import '../../widgets/form_column.dart';
import '../error_messages.dart';

/// Email and password for the current server; signed in, the router moves to /home. Says why the
/// last session ended when the server ended it.
class LoginScreen extends ConsumerStatefulWidget {
  const LoginScreen({super.key});

  @override
  ConsumerState<LoginScreen> createState() => _LoginScreenState();
}

class _LoginScreenState extends ConsumerState<LoginScreen> {
  final _email = TextEditingController();
  final _password = TextEditingController();
  var _busy = false;
  String? _error;

  @override
  void dispose() {
    _email.dispose();
    _password.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    final l10n = SfmLocalizations.of(context);
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await ref
          .read(sessionControllerProvider.notifier)
          .signIn(email: _email.text.trim(), password: _password.text);
    } on Exception catch (e) {
      if (mounted) {
        setState(() => _error = messageForError(l10n, e));
      }
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final theme = Theme.of(context);
    final session = ref.watch(sessionControllerProvider).value;
    final signedOut = session is SignedOut ? session : null;
    return Scaffold(
      appBar: AppBar(
        automaticallyImplyLeading: false,
        title: Text(l10n.loginTitle),
        actions: const [InsecureIndicator()], // the password goes out as it is over http
      ),
      body: AutofillGroup(
        child: FormColumn(
          children: [
            if (signedOut != null)
              Text(
                signedOut.server.name,
                textAlign: TextAlign.center,
                style: theme.textTheme.titleMedium?.copyWith(color: theme.colorScheme.primary),
              ),
            if (signedOut?.reason != null)
              SfmBanner(
                message: l10n.sessionEndedNotice,
                tone: SfmTone.warning,
                icon: Icons.info_outline,
              ),
            TextField(
              key: const Key('login.email'),
              controller: _email,
              enabled: !_busy,
              autofocus: true,
              autocorrect: false,
              keyboardType: TextInputType.emailAddress,
              textInputAction: TextInputAction.next,
              autofillHints: const [AutofillHints.email, AutofillHints.username],
              decoration: InputDecoration(labelText: l10n.fieldEmail),
            ),
            TextField(
              key: const Key('login.password'),
              controller: _password,
              enabled: !_busy,
              obscureText: true,
              textInputAction: TextInputAction.done,
              autofillHints: const [AutofillHints.password],
              onSubmitted: (_) => _submit(),
              decoration: InputDecoration(labelText: l10n.fieldPassword),
            ),
            if (_error case final error?) ErrorBanner(error),
            BusyButton(
              key: const Key('login.submit'),
              label: l10n.loginSubmit,
              busy: _busy,
              onPressed: _submit,
            ),
            TextButton(
              onPressed: _busy ? null : () => context.go('/connect'),
              child: Text(l10n.loginChangeServer),
            ),
          ],
        ),
      ),
    );
  }
}
