// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';

import '../tokens.dart';

/// A transcript that can be corrected: statusText (with busy, a static Icons.hourglass_top before
/// it) replaces the text while there is none; with onSave, an edit button (tooltip editLabel,
/// Key('sfm.transcript.edit')) turns it into a text field (Key('sfm.transcript.field')) with save
/// and cancel; a blank text is not saved. onSave gets the trimmed text, and the buttons wait for
/// it. When it throws an Exception, the field stays open with what was typed: telling what went
/// wrong is the caller's.
class SfmTranscriptView extends StatefulWidget {
  const SfmTranscriptView({
    super.key,
    required this.text,
    this.statusText,
    this.busy = false,
    this.onSave,
    required this.editLabel,
    required this.saveLabel,
    required this.cancelLabel,
  });

  final String text;
  final String? statusText;
  final bool busy;
  final Future<void> Function(String text)? onSave;
  final String editLabel;
  final String saveLabel;
  final String cancelLabel;

  @override
  State<SfmTranscriptView> createState() => _SfmTranscriptViewState();
}

class _SfmTranscriptViewState extends State<SfmTranscriptView> {
  final _controller = TextEditingController();
  bool _editing = false;
  bool _saving = false;

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  void _edit() => setState(() {
    _controller.text = widget.text;
    _editing = true;
  });

  void _cancel() => setState(() => _editing = false);

  Future<void> _save(Future<void> Function(String text) onSave) async {
    final text = _controller.text.trim();
    if (text.isEmpty) {
      return;
    }
    setState(() => _saving = true);
    try {
      await onSave(text);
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
    final onSave = widget.onSave;
    if (_editing && onSave != null) {
      return _editor(onSave);
    }
    final theme = Theme.of(context);
    final scheme = theme.colorScheme;
    final statusText = widget.statusText;
    final Widget body;
    if (widget.text.isEmpty && statusText != null) {
      final style = theme.textTheme.bodyMedium?.copyWith(color: scheme.onSurfaceVariant);
      body = Row(
        children: [
          if (widget.busy) ...[
            Icon(Icons.hourglass_top, size: 18, color: scheme.onSurfaceVariant),
            const SizedBox(width: SfmTokens.space2),
          ],
          Expanded(child: Text(statusText, style: style)),
        ],
      );
    } else {
      body = SelectableText(widget.text, style: theme.textTheme.bodyMedium);
    }
    return Row(
      children: [
        Expanded(child: body),
        if (onSave != null)
          IconButton(
            key: const Key('sfm.transcript.edit'),
            tooltip: widget.editLabel,
            onPressed: _edit,
            icon: const Icon(Icons.edit_outlined),
          ),
      ],
    );
  }

  Widget _editor(Future<void> Function(String text) onSave) => Column(
    crossAxisAlignment: CrossAxisAlignment.stretch,
    children: [
      TextField(
        key: const Key('sfm.transcript.field'),
        controller: _controller,
        autofocus: true,
        readOnly: _saving,
        minLines: 1,
        maxLines: null,
        keyboardType: TextInputType.multiline,
      ),
      const SizedBox(height: SfmTokens.space2),
      ValueListenableBuilder(
        valueListenable: _controller,
        builder: (context, value, _) => Row(
          mainAxisAlignment: MainAxisAlignment.end,
          children: [
            TextButton(onPressed: _saving ? null : _cancel, child: Text(widget.cancelLabel)),
            const SizedBox(width: SfmTokens.space2),
            FilledButton(
              onPressed: _saving || value.text.trim().isEmpty ? null : () => _save(onSave),
              child: Text(widget.saveLabel),
            ),
          ],
        ),
      ),
    ],
  );
}
