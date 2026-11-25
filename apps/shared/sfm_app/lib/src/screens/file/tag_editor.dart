// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../l10n/sfm_localizations.dart';
import '../../providers.dart';
import '../error_messages.dart';

/// The file's tags: the user's, and the AI's with their mark (removing one tells the server it was
/// wrong); a field adds one. Each change sends the whole list with its sources.
class TagEditor extends ConsumerStatefulWidget {
  const TagEditor({super.key, required this.file});

  final SfmFile file;

  @override
  ConsumerState<TagEditor> createState() => _TagEditorState();
}

class _TagEditorState extends ConsumerState<TagEditor> {
  late var _tags = widget.file.tags;
  final _add = TextEditingController();
  var _busy = false;

  @override
  void didUpdateWidget(TagEditor oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (!_busy && oldWidget.file.tags != widget.file.tags) {
      _tags = widget.file.tags;
    }
  }

  @override
  void dispose() {
    _add.dispose();
    super.dispose();
  }

  void _submit(String text) {
    final name = text.trim();
    _add.clear();
    if (name.isNotEmpty && !_tags.any((t) => t.name == name)) {
      _save([..._tags, SfmTag(name: name, source: SfmTagSource.user)]);
    }
  }

  Future<void> _save(List<SfmTag> tags) async {
    final l10n = SfmLocalizations.of(context);
    final messenger = ScaffoldMessenger.of(context);
    // The lists are dropped also when the user has moved on before the answer: not with ref.
    final container = ProviderScope.containerOf(context, listen: false);
    final before = _tags;
    setState(() {
      _tags = tags;
      _busy = true;
    });
    try {
      final file = await ref.read(tagsRepositoryProvider).setFileTags(widget.file.id, tags);
      if (mounted) {
        setState(() => _tags = file.tags);
      }
      container
        ..invalidate(fileProvider(widget.file.id))
        ..invalidate(filesListProvider);
    } on Exception catch (e) {
      if (mounted) {
        setState(() => _tags = before);
      }
      messenger.showSnackBar(SnackBar(content: Text(messageForError(l10n, e))));
    } finally {
      if (mounted) {
        setState(() => _busy = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        Wrap(
          spacing: SfmTokens.space2,
          runSpacing: SfmTokens.space2,
          children: [
            for (final tag in _tags)
              if (tag.source == SfmTagSource.ai)
                Tooltip(
                  message: l10n.tagAiTooltip,
                  child: SfmChip(
                    label: tag.name,
                    tone: SfmTone.ai,
                    icon: Icons.auto_awesome,
                    onDeleted: _busy ? null : () => _save([..._tags]..remove(tag)),
                  ),
                )
              else
                SfmChip(
                  label: tag.name,
                  onDeleted: _busy ? null : () => _save([..._tags]..remove(tag)),
                ),
          ],
        ),
        const SizedBox(height: SfmTokens.space3),
        TextField(
          key: const Key('tags.add'),
          controller: _add,
          enabled: !_busy,
          textInputAction: TextInputAction.done,
          onSubmitted: _submit,
          decoration: InputDecoration(
            hintText: l10n.tagAddHint,
            prefixIcon: const Icon(Icons.sell),
          ),
        ),
        // While the list goes to the server.
        if (_busy) const LinearProgressIndicator(),
      ],
    );
  }
}
