// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';

import '../../l10n/sfm_localizations.dart';

/// Asks for a name; null when cancelled or left blank. With [selectBaseName] the name comes
/// selected without its extension, ready to be typed over.
Future<String?> showNameDialog(
  BuildContext context, {
  required String title,
  required String label,
  required String action,
  String initial = '',
  bool selectBaseName = false,
}) => showDialog<String>(
  context: context,
  builder: (context) => _NameDialog(
    title: title,
    label: label,
    action: action,
    initial: initial,
    selectBaseName: selectBaseName,
  ),
);

class _NameDialog extends StatefulWidget {
  const _NameDialog({
    required this.title,
    required this.label,
    required this.action,
    required this.initial,
    required this.selectBaseName,
  });

  final String title;
  final String label;
  final String action;
  final String initial;
  final bool selectBaseName;

  @override
  State<_NameDialog> createState() => _NameDialogState();
}

class _NameDialogState extends State<_NameDialog> {
  late final _name = TextEditingController(text: widget.initial);

  @override
  void initState() {
    super.initState();
    final dot = widget.initial.lastIndexOf('.');
    _name.selection = TextSelection(
      baseOffset: 0,
      extentOffset: widget.selectBaseName && dot > 0 ? dot : widget.initial.length,
    );
  }

  @override
  void dispose() {
    _name.dispose();
    super.dispose();
  }

  void _submit() {
    final name = _name.text.trim();
    Navigator.of(context).pop(name.isEmpty ? null : name);
  }

  @override
  Widget build(BuildContext context) => AlertDialog(
    title: Text(widget.title),
    content: TextField(
      controller: _name,
      autofocus: true,
      textInputAction: TextInputAction.done,
      onSubmitted: (_) => _submit(),
      decoration: InputDecoration(labelText: widget.label),
    ),
    actions: [
      TextButton(
        onPressed: () => Navigator.of(context).pop(),
        child: Text(SfmLocalizations.of(context).actionCancel),
      ),
      FilledButton(onPressed: _submit, child: Text(widget.action)),
    ],
  );
}
