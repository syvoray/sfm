// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../l10n/sfm_localizations.dart';
import '../../providers.dart';
import '../../widgets/form_column.dart';
import '../error_messages.dart';

/// Creates a user ([user] null), or edits one: role, account enabled, a new password. An error
/// stays in the dialog.
Future<void> showUserDialog(BuildContext context, {SfmUser? user}) => showDialog<void>(
  context: context,
  builder: (context) => UserDialog(user: user),
);

class UserDialog extends ConsumerStatefulWidget {
  const UserDialog({super.key, this.user});

  final SfmUser? user;

  @override
  ConsumerState<UserDialog> createState() => _UserDialogState();
}

class _UserDialogState extends ConsumerState<UserDialog> {
  final _name = TextEditingController();
  final _email = TextEditingController();
  final _password = TextEditingController();
  late var _role = widget.user?.role ?? SfmUserRole.user;
  late var _active = !(widget.user?.disabled ?? false);
  var _busy = false;
  String? _error;

  bool get _creating => widget.user == null;

  @override
  void dispose() {
    _name.dispose();
    _email.dispose();
    _password.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    final l10n = SfmLocalizations.of(context);
    final navigator = Navigator.of(context);
    final admin = ref.read(apiProvider)!.admin;
    final user = widget.user;
    setState(() {
      _busy = true;
      _error = null;
    });
    try {
      if (user == null) {
        await admin.createUser(
          email: _email.text.trim(),
          name: _name.text.trim(),
          password: _password.text,
          role: userRoleToApi(_role),
        );
      } else {
        await admin.updateUser(
          user.id,
          role: _role == user.role ? null : userRoleToApi(_role),
          disabled: _active == !user.disabled ? null : !_active,
          password: _password.text.isEmpty ? null : _password.text,
        );
      }
      ref.invalidate(usersProvider);
      navigator.pop();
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
    return AlertDialog(
      title: Text(widget.user?.name ?? l10n.adminUserCreate),
      content: SizedBox(
        width: 400,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              if (_creating) ...[
                TextField(
                  key: const Key('user.name'),
                  controller: _name,
                  enabled: !_busy,
                  decoration: InputDecoration(labelText: l10n.fieldName),
                ),
                TextField(
                  key: const Key('user.email'),
                  controller: _email,
                  enabled: !_busy,
                  keyboardType: TextInputType.emailAddress,
                  autocorrect: false,
                  decoration: InputDecoration(labelText: l10n.fieldEmail),
                ),
              ] else
                Text(widget.user!.email, style: theme.textTheme.bodyMedium),
              TextField(
                key: Key(_creating ? 'user.password' : 'user.newPassword'),
                controller: _password,
                enabled: !_busy,
                obscureText: true,
                decoration: InputDecoration(
                  labelText: _creating ? l10n.fieldPassword : l10n.fieldNewPassword,
                  helperText: l10n.fieldPasswordHelp,
                ),
              ),
              const SizedBox(height: SfmTokens.space4),
              Text(l10n.fieldRole, style: theme.textTheme.labelLarge),
              const SizedBox(height: SfmTokens.space2),
              SegmentedButton<SfmUserRole>(
                showSelectedIcon: false,
                segments: [
                  ButtonSegment(value: SfmUserRole.admin, label: Text(l10n.roleAdmin)),
                  ButtonSegment(value: SfmUserRole.user, label: Text(l10n.roleUser)),
                ],
                selected: {_role},
                onSelectionChanged: _busy
                    ? null
                    : (choice) => setState(() => _role = choice.single),
              ),
              if (!_creating)
                SwitchListTile(
                  contentPadding: EdgeInsets.zero,
                  title: Text(l10n.userAccountActive),
                  value: _active,
                  onChanged: _busy ? null : (on) => setState(() => _active = on),
                ),
              if (_error case final error?) ...[
                const SizedBox(height: SfmTokens.space3),
                ErrorBanner(error),
              ],
              // While the change goes to the server.
              if (_busy) ...[
                const SizedBox(height: SfmTokens.space3),
                const LinearProgressIndicator(),
              ],
            ],
          ),
        ),
      ),
      actions: [
        TextButton(
          onPressed: _busy ? null : () => Navigator.of(context).pop(),
          child: Text(l10n.actionCancel),
        ),
        FilledButton(
          onPressed: _busy ? null : _submit,
          child: Text(_creating ? l10n.actionCreate : l10n.actionSave),
        ),
      ],
    );
  }
}
