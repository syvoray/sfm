// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../l10n/sfm_localizations.dart';
import '../labels.dart';

/// Name, preset, address (prefilled with the preset's) and key (obscured; only for presets that
/// need one). Keys: connection.name, connection.preset, connection.url, connection.key,
/// connection.removeKey (editing a connection with a key) and connection.save.
Future<SfmAiConnectionInput?> showConnectionDialog(
  BuildContext context, {
  required List<SfmAiPreset> presets,
  SfmAiConnection? editing,
}) => showDialog<SfmAiConnectionInput>(
  context: context,
  builder: (context) => _ConnectionDialog(presets: presets, editing: editing),
);

class _ConnectionDialog extends StatefulWidget {
  const _ConnectionDialog({required this.presets, this.editing});

  final List<SfmAiPreset> presets;
  final SfmAiConnection? editing;

  @override
  State<_ConnectionDialog> createState() => _ConnectionDialogState();
}

class _ConnectionDialogState extends State<_ConnectionDialog> {
  /// Level 1 first, then by name.
  late final List<SfmAiPreset> _presets = [...widget.presets]
    ..sort((a, b) => a.tier != b.tier ? a.tier.compareTo(b.tier) : a.name.compareTo(b.name));
  late final _name = TextEditingController(text: widget.editing?.name ?? '');
  late final _url = TextEditingController(text: widget.editing?.baseUrl ?? '');
  final _key = TextEditingController();
  late SfmAiPreset? _preset = _presets
      .where((p) => p.id == (widget.editing?.presetId ?? ''))
      .firstOrNull;
  bool _removeKey = false;

  @override
  void dispose() {
    _name.dispose();
    _url.dispose();
    _key.dispose();
    super.dispose();
  }

  void _choose(SfmAiPreset? preset) => setState(() {
    _preset = preset;
    if (preset != null) {
      _url.text = preset.defaultBaseUrl;
    }
  });

  void _save() {
    final preset = _preset;
    if (preset == null) {
      return;
    }
    final name = _name.text.trim();
    final key = _key.text.trim();
    final editing = widget.editing;
    Navigator.of(context).pop(
      SfmAiConnectionInput(
        name: name.isEmpty ? (editing?.name ?? preset.name) : name,
        presetId: preset.id,
        baseUrl: _url.text.trim(),
        apiKey: _removeKey ? '' : (key.isEmpty ? null : key),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final theme = Theme.of(context);
    final preset = _preset;
    final editing = widget.editing;
    return AlertDialog(
      title: Text(editing == null ? l10n.aiConnectionAdd : l10n.aiConnectionEdit),
      content: SizedBox(
        width: 520,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            spacing: SfmTokens.space3,
            children: [
              DropdownMenu<SfmAiPreset>(
                key: const Key('connection.preset'),
                expandedInsets: EdgeInsets.zero,
                initialSelection: preset,
                label: Text(l10n.aiConnectionPreset),
                dropdownMenuEntries: [
                  for (final p in _presets) DropdownMenuEntry(value: p, label: p.name),
                ],
                onSelected: _choose,
              ),
              TextField(
                key: const Key('connection.name'),
                controller: _name,
                decoration: InputDecoration(labelText: l10n.fieldName),
              ),
              TextField(
                key: const Key('connection.url'),
                controller: _url,
                keyboardType: TextInputType.url,
                decoration: InputDecoration(labelText: l10n.aiConnectionUrl),
              ),
              Text(
                l10n.aiLocalCaveat,
                style: theme.textTheme.bodySmall?.copyWith(
                  color: theme.colorScheme.onSurfaceVariant,
                ),
              ),
              if (preset?.needsKey ?? false) ...[
                TextField(
                  key: const Key('connection.key'),
                  controller: _key,
                  obscureText: true,
                  enabled: !_removeKey,
                  decoration: InputDecoration(
                    labelText: l10n.aiConnectionKey,
                    helperText: editing?.hasCredential ?? false ? l10n.aiConnectionKeyKeep : null,
                  ),
                ),
                if (editing?.hasCredential ?? false)
                  CheckboxListTile(
                    key: const Key('connection.removeKey'),
                    contentPadding: EdgeInsets.zero,
                    value: _removeKey,
                    onChanged: (value) => setState(() => _removeKey = value ?? false),
                    title: Text(l10n.aiConnectionKeyRemove),
                    controlAffinity: ListTileControlAffinity.leading,
                  ),
              ],
            ],
          ),
        ),
      ),
      actions: [
        TextButton(onPressed: () => Navigator.of(context).pop(), child: Text(l10n.actionCancel)),
        FilledButton(
          key: const Key('connection.save'),
          onPressed: preset == null ? null : _save,
          child: Text(l10n.actionSave),
        ),
      ],
    );
  }
}

/// Registers a model by hand: name and roles among the preset's.
Future<(String name, Set<SfmAiRole> roles)?> showModelDialog(
  BuildContext context, {
  required SfmAiPreset preset,
}) => showDialog<(String, Set<SfmAiRole>)>(
  context: context,
  builder: (context) => _ModelDialog(preset: preset),
);

class _ModelDialog extends StatefulWidget {
  const _ModelDialog({required this.preset});

  final SfmAiPreset preset;

  @override
  State<_ModelDialog> createState() => _ModelDialogState();
}

class _ModelDialogState extends State<_ModelDialog> {
  final _name = TextEditingController();
  final _roles = <SfmAiRole>{};

  @override
  void dispose() {
    _name.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    return AlertDialog(
      title: Text(l10n.aiModelRegister),
      content: SizedBox(
        width: 460,
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            TextField(
              key: const Key('model.name'),
              controller: _name,
              autofocus: true,
              decoration: InputDecoration(labelText: l10n.aiModelNameLabel),
              onChanged: (_) => setState(() {}),
            ),
            const SizedBox(height: SfmTokens.space2),
            for (final role in SfmAiRole.values)
              if (widget.preset.roles.containsKey(role))
                CheckboxListTile(
                  key: Key('model.role.${role.name}'),
                  contentPadding: EdgeInsets.zero,
                  value: _roles.contains(role),
                  onChanged: (value) =>
                      setState(() => value ?? false ? _roles.add(role) : _roles.remove(role)),
                  title: Text(roleTitle(l10n, role)),
                  controlAffinity: ListTileControlAffinity.leading,
                ),
          ],
        ),
      ),
      actions: [
        TextButton(onPressed: () => Navigator.of(context).pop(), child: Text(l10n.actionCancel)),
        FilledButton(
          key: const Key('model.save'),
          onPressed: _name.text.trim().isEmpty || _roles.isEmpty
              ? null
              : () => Navigator.of(context).pop((_name.text.trim(), {..._roles})),
          child: Text(l10n.aiModelAdd),
        ),
      ],
    );
  }
}
