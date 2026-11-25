// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter/services.dart';
import 'package:material_ui/material_ui.dart';

import '../tokens.dart';

class SfmCommand {
  const SfmCommand({
    required this.id,
    required this.label,
    required this.icon,
    this.shortcutLabel,
    required this.onSelected,
  });

  final String id;
  final String label;
  final IconData icon;
  final String? shortcutLabel;
  final VoidCallback onSelected;
}

abstract final class SfmCommandPalette {
  /// A dialog with a filter field and the commands whose label contains the text (ignoring case
  /// and accents). Enter runs the highlighted command (the first by default); arrows move the
  /// highlight; Escape closes.
  static Future<void> show(
    BuildContext context, {
    required List<SfmCommand> commands,
    required String hintText,
    required String emptyText,
  }) async {
    final chosen = await showDialog<SfmCommand>(
      context: context,
      builder: (context) => _Palette(commands: commands, hintText: hintText, emptyText: emptyText),
    );
    chosen?.onSelected();
  }
}

const _accents = {
  'á': 'a', 'à': 'a', 'â': 'a', 'ã': 'a', 'ä': 'a', //
  'é': 'e', 'ê': 'e', 'í': 'i', 'ó': 'o', 'ô': 'o', 'õ': 'o', 'ú': 'u', 'ü': 'u', 'ç': 'c',
};

/// Lower case without the Portuguese and English accents.
String _plain(String text) => text.toLowerCase().split('').map((c) => _accents[c] ?? c).join();

class _Palette extends StatefulWidget {
  const _Palette({required this.commands, required this.hintText, required this.emptyText});

  final List<SfmCommand> commands;
  final String hintText;
  final String emptyText;

  @override
  State<_Palette> createState() => _PaletteState();
}

class _PaletteState extends State<_Palette> {
  String _filter = '';
  int _highlight = 0;

  List<SfmCommand> get _shown {
    final filter = _plain(_filter.trim());
    return [
      for (final c in widget.commands)
        if (_plain(c.label).contains(filter)) c,
    ];
  }

  void _move(int by) {
    final count = _shown.length;
    if (count > 0) {
      setState(() => _highlight = (_highlight + by) % count);
    }
  }

  void _run([int? index]) {
    final shown = _shown;
    final i = index ?? _highlight;
    if (i < shown.length) {
      Navigator.of(context).pop(shown[i]);
    }
  }

  @override
  Widget build(BuildContext context) {
    final shown = _shown;
    final theme = Theme.of(context);
    return Dialog(
      alignment: Alignment.topCenter,
      insetPadding: const EdgeInsets.fromLTRB(
        SfmTokens.space4,
        80,
        SfmTokens.space4,
        SfmTokens.space4,
      ),
      child: ConstrainedBox(
        constraints: const BoxConstraints(maxWidth: 560, maxHeight: 420),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Padding(
              padding: const EdgeInsets.all(SfmTokens.space3),
              child: CallbackShortcuts(
                bindings: {
                  const SingleActivator(LogicalKeyboardKey.arrowDown): () => _move(1),
                  const SingleActivator(LogicalKeyboardKey.arrowUp): () => _move(-1),
                  const SingleActivator(LogicalKeyboardKey.enter): _run,
                  const SingleActivator(LogicalKeyboardKey.escape): () =>
                      Navigator.of(context).pop(),
                },
                child: TextField(
                  autofocus: true,
                  decoration: InputDecoration(
                    hintText: widget.hintText,
                    prefixIcon: const Icon(Icons.search),
                  ),
                  onChanged: (text) => setState(() {
                    _filter = text;
                    _highlight = 0;
                  }),
                  onSubmitted: (_) => _run(),
                ),
              ),
            ),
            Flexible(
              child: shown.isEmpty
                  ? Padding(
                      padding: const EdgeInsets.all(SfmTokens.space6),
                      child: Text(widget.emptyText, style: theme.textTheme.bodyMedium),
                    )
                  : ListView(
                      shrinkWrap: true,
                      padding: const EdgeInsets.only(bottom: SfmTokens.space2),
                      children: [
                        for (final (i, c) in shown.indexed)
                          ListTile(
                            leading: Icon(c.icon),
                            title: Text(c.label),
                            trailing: c.shortcutLabel == null
                                ? null
                                : Text(c.shortcutLabel!, style: theme.textTheme.labelMedium),
                            selected: i == _highlight,
                            selectedTileColor: theme.colorScheme.secondaryContainer,
                            onTap: () => _run(i),
                          ),
                      ],
                    ),
            ),
          ],
        ),
      ),
    );
  }
}
