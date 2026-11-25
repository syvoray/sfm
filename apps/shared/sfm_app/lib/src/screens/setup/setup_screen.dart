// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_core/providers.dart';

import '../../l10n/sfm_localizations.dart';
import '../../shell/status_area.dart';
import '../../widgets/form_column.dart';
import '../error_messages.dart';

/// The first administrator of a server with no accounts; signed in, the router moves to /home.
class SetupScreen extends ConsumerStatefulWidget {
  const SetupScreen({super.key});

  @override
  ConsumerState<SetupScreen> createState() => _SetupScreenState();
}

class _SetupScreenState extends ConsumerState<SetupScreen> {
  final _name = TextEditingController();
  final _email = TextEditingController();
  final _password = TextEditingController();
  var _busy = false;
  String? _error;

  @override
  void dispose() {
    _name.dispose();
    _email.dispose();
    _password.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    final l10n = SfmLocalizations.of(context);
    final messenger = ScaffoldMessenger.of(context);
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      await ref
          .read(sessionControllerProvider.notifier)
          .createFirstAdmin(
            email: _email.text.trim(),
            name: _name.text.trim(),
            password: _password.text,
          );
    } on Exception catch (e) {
      if (e is SfmApiException && e.code == 'setup_done') {
        // Someone created it first: say so (the snack bar outlives this screen) and look at the
        // server again, which moves to /login.
        messenger.showSnackBar(SnackBar(content: Text(l10n.setupDone)));
        ref.invalidate(sessionControllerProvider);
      } else if (mounted) {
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
    return Scaffold(
      appBar: AppBar(
        automaticallyImplyLeading: false,
        title: Text(l10n.setupTitle),
        actions: const [InsecureIndicator()], // the password goes out as it is over http
      ),
      body: AutofillGroup(
        child: FormColumn(
          children: [
            Text(l10n.setupIntro, style: Theme.of(context).textTheme.bodyLarge),
            TextField(
              key: const Key('setup.name'),
              controller: _name,
              enabled: !_busy,
              autofocus: true,
              textInputAction: TextInputAction.next,
              autofillHints: const [AutofillHints.name],
              decoration: InputDecoration(labelText: l10n.fieldName),
            ),
            TextField(
              key: const Key('setup.email'),
              controller: _email,
              enabled: !_busy,
              autocorrect: false,
              keyboardType: TextInputType.emailAddress,
              textInputAction: TextInputAction.next,
              autofillHints: const [AutofillHints.email],
              decoration: InputDecoration(labelText: l10n.fieldEmail),
            ),
            TextField(
              key: const Key('setup.password'),
              controller: _password,
              enabled: !_busy,
              obscureText: true,
              textInputAction: TextInputAction.done,
              autofillHints: const [AutofillHints.newPassword],
              onSubmitted: (_) => _submit(),
              decoration: InputDecoration(
                labelText: l10n.fieldPassword,
                helperText: l10n.fieldPasswordHelp,
              ),
            ),
            if (_error case final error?) ErrorBanner(error),
            BusyButton(
              key: const Key('setup.submit'),
              label: l10n.setupSubmit,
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
