// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../l10n/sfm_localizations.dart';

/// A field the user can correct in place: `Key('insights.<field>')` shows the value; the edit
/// button (`Key('insights.<field>.edit')`) opens a text field (`Key('insights.<field>.field')`);
/// "Edited by you" when corrected. Save waits for onSave and is off while the text is blank;
/// when onSave throws an Exception the field stays open with what was typed (the caller says
/// what went wrong).
class CorrectableField extends StatefulWidget {
  const CorrectableField({
    super.key,
    required this.field,
    required this.label,
    required this.value,
    required this.edited,
    required this.onSave,
    this.maxLines = 1,
    this.maxLength,
  });

  final String field; // title | summary | doc_type
  final String label;
  final String value;
  final bool edited;
  final Future<void> Function(String value) onSave;
  final int maxLines;

  /// The most characters a correction keeps, as the server counts them.
  final int? maxLength;

  @override
  State<CorrectableField> createState() => _CorrectableFieldState();
}

class _CorrectableFieldState extends State<CorrectableField> {
  final _controller = TextEditingController();
  bool _editing = false;
  bool _saving = false;

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  Future<void> _save() async {
    setState(() => _saving = true);
    try {
      await widget.onSave(_controller.text.trim());
      if (mounted) {
        setState(() => _editing = false);
      }
    } on Exception {
      // The caller tells what went wrong; what was typed stays in the field.
    } finally {
      if (mounted) {
        setState(() => _saving = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final theme = Theme.of(context);
    final field = widget.field;
    if (_editing) {
      return Padding(
        padding: const EdgeInsets.symmetric(vertical: SfmTokens.space2),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            TextField(
              key: Key('insights.$field.field'),
              controller: _controller,
              autofocus: true,
              readOnly: _saving,
              minLines: 1,
              maxLines: widget.maxLines,
              maxLength: widget.maxLength,
              decoration: InputDecoration(labelText: widget.label),
            ),
            const SizedBox(height: SfmTokens.space2),
            ValueListenableBuilder(
              valueListenable: _controller,
              builder: (context, value, _) => Row(
                mainAxisAlignment: MainAxisAlignment.end,
                children: [
                  TextButton(
                    onPressed: _saving ? null : () => setState(() => _editing = false),
                    child: Text(l10n.actionCancel),
                  ),
                  const SizedBox(width: SfmTokens.space2),
                  FilledButton(
                    onPressed: _saving || value.text.trim().isEmpty ? null : _save,
                    child: Text(l10n.actionSave),
                  ),
                ],
              ),
            ),
          ],
        ),
      );
    }
    return ListTile(
      contentPadding: EdgeInsets.zero,
      title: Text(widget.label, style: theme.textTheme.labelMedium),
      subtitle: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          SelectableText(
            widget.value,
            key: Key('insights.$field'),
            style: theme.textTheme.bodyLarge,
          ),
          if (widget.edited)
            Text(
              l10n.insightsEditedByYou,
              style: theme.textTheme.labelSmall?.copyWith(color: theme.colorScheme.primary),
            ),
        ],
      ),
      trailing: IconButton(
        key: Key('insights.$field.edit'),
        tooltip: l10n.insightsEdit,
        icon: const Icon(Icons.edit_outlined),
        onPressed: () => setState(() {
          _controller.text = widget.value;
          _editing = true;
        }),
      ),
    );
  }
}
