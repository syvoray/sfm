// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/sfm_api.dart' show SfmApiException;
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../l10n/sfm_localizations.dart';
import '../../screens/error_messages.dart';
import '../../widgets/system_back.dart';
import '../admin_sections_bar.dart';
import '../labels.dart';
import 'confirm_dialogs.dart';

/// The rule the server checks a category key against.
final _key = RegExp(r'^[a-z][a-z0-9_]{0,31}$');

/// One category being edited; a new one (fresh) can still change its key.
class _Row {
  _Row(SfmTaxonomyCategory c, {this.fresh = false})
    : key = TextEditingController(text: c.key),
      label = TextEditingController(text: c.label),
      description = TextEditingController(text: c.description ?? '');

  final bool fresh;
  final TextEditingController key;
  final TextEditingController label;
  final TextEditingController description;

  SfmTaxonomyCategory get category {
    final description = this.description.text.trim();
    return SfmTaxonomyCategory(
      key: key.text.trim(),
      label: label.text.trim(),
      description: description.isEmpty ? null : description,
    );
  }

  void dispose() {
    key.dispose();
    label.dispose();
    description.dispose();
  }
}

/// The categories (key, label, description) to edit, add (Key('taxonomy.add')), move and remove;
/// Save (Key('taxonomy.save')); Reanalyze files (Key('taxonomy.reanalyze')), so that the new
/// categories reach the files already analysed.
class TaxonomyScreen extends ConsumerStatefulWidget {
  const TaxonomyScreen({super.key});

  @override
  ConsumerState<TaxonomyScreen> createState() => _TaxonomyScreenState();
}

class _TaxonomyScreenState extends ConsumerState<TaxonomyScreen> {
  List<_Row>? _rows;
  Object? _loadError;
  bool _saving = false;

  @override
  void initState() {
    super.initState();
    unawaited(_load());
  }

  @override
  void dispose() {
    for (final row in _rows ?? const <_Row>[]) {
      row.dispose();
    }
    super.dispose();
  }

  Future<void> _load() async {
    try {
      final categories = await ref.read(analysisRepositoryProvider).taxonomy();
      if (mounted) {
        setState(() => _rows = [for (final c in categories) _Row(c)]);
      }
    } on Exception catch (e) {
      if (mounted) {
        setState(() => _loadError = e);
      }
    }
  }

  /// The key, then the label and description, then the buttons, side by side; on a phone the key
  /// and the buttons over the label and description, which take the whole width there.
  static Widget _categoryRow({
    required bool compact,
    required Widget keyField,
    required Widget details,
    required List<Widget> actions,
  }) => compact
      ? Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          spacing: SfmTokens.space1,
          children: [
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              spacing: SfmTokens.space2,
              children: [
                Expanded(child: keyField),
                ...actions,
              ],
            ),
            details,
          ],
        )
      : Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          spacing: SfmTokens.space2,
          children: [
            SizedBox(width: 160, child: keyField),
            Expanded(child: details),
            ...actions,
          ],
        );

  /// What the server checks: unique keys of the right form, labels, at least one category.
  static bool _valid(List<SfmTaxonomyCategory> categories) {
    final keys = {for (final c in categories) c.key};
    return categories.isNotEmpty &&
        keys.length == categories.length &&
        categories.every((c) => _key.hasMatch(c.key) && c.label.isNotEmpty);
  }

  Future<void> _save() async {
    final l10n = SfmLocalizations.of(context);
    final messenger = ScaffoldMessenger.of(context);
    void say(String message) => messenger
      ..hideCurrentSnackBar()
      ..showSnackBar(SnackBar(content: Text(message)));
    final categories = [for (final row in _rows!) row.category];
    if (!_valid(categories)) {
      say(l10n.taxonomyInvalid);
      return;
    }
    setState(() => _saving = true);
    try {
      await ref.read(analysisRepositoryProvider).replaceTaxonomy(categories);
      ref.invalidate(taxonomyProvider);
      say(l10n.taxonomySaved);
    } on SfmApiException catch (e) {
      say(e.code == 'invalid_taxonomy' ? l10n.taxonomyInvalid : messageForError(l10n, e));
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
    final rows = _rows;
    final loadError = _loadError;
    final compact = MediaQuery.sizeOf(context).width < SfmBreakpoints.medium;
    return SystemBack(
      onBack: () => context.go('/home'),
      child: Scaffold(
        appBar: AppBar(title: Text(l10n.adminSectionTaxonomy)),
        // Add and Save stay in sight, however long the list.
        bottomNavigationBar: SafeArea(
          child: Padding(
            padding: const EdgeInsets.symmetric(
              horizontal: SfmTokens.space4,
              vertical: SfmTokens.space2,
            ),
            child: Row(
              children: [
                // It gives way on a narrow phone, so that Save keeps its place.
                Flexible(
                  child: TextButton.icon(
                    key: const Key('taxonomy.add'),
                    onPressed: rows == null
                        ? null
                        : () => setState(
                            () => rows.add(
                              _Row(const SfmTaxonomyCategory(key: '', label: ''), fresh: true),
                            ),
                          ),
                    icon: const Icon(Icons.add),
                    label: Text(l10n.taxonomyAdd, overflow: TextOverflow.ellipsis),
                  ),
                ),
                const Spacer(),
                FilledButton(
                  key: const Key('taxonomy.save'),
                  onPressed: rows == null || _saving ? null : () => unawaited(_save()),
                  child: Text(l10n.actionSave),
                ),
              ],
            ),
          ),
        ),
        // A column and not a lazy list: every row is built, so a new one far down can be typed in.
        body: SingleChildScrollView(
          padding: const EdgeInsets.only(bottom: SfmTokens.space8),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.stretch,
            children: [
              const AdminSectionsBar(current: '/admin/taxonomy'),
              Padding(
                padding: const EdgeInsets.all(SfmTokens.space4),
                child: Text(l10n.taxonomyHelp),
              ),
              if (rows == null && loadError != null)
                SfmErrorView(
                  title: messageForError(l10n, loadError),
                  retryLabel: l10n.actionRetry,
                  onRetry: () {
                    setState(() => _loadError = null);
                    unawaited(_load());
                  },
                ),
              if (rows != null)
                for (final (n, row) in rows.indexed)
                  Padding(
                    key: Key('taxonomy.row.$n'),
                    padding: const EdgeInsets.symmetric(
                      horizontal: SfmTokens.space4,
                      vertical: SfmTokens.space2,
                    ),
                    child: _categoryRow(
                      compact: compact,
                      keyField: TextField(
                        key: Key('taxonomy.row.$n.key'),
                        controller: row.key,
                        readOnly: !row.fresh,
                        decoration: InputDecoration(
                          labelText: l10n.taxonomyKey,
                          hintText: row.fresh ? l10n.taxonomyKeyHint : null,
                        ),
                      ),
                      details: Column(
                        crossAxisAlignment: CrossAxisAlignment.stretch,
                        spacing: SfmTokens.space1,
                        children: [
                          TextField(
                            key: Key('taxonomy.row.$n.label'),
                            controller: row.label,
                            decoration: InputDecoration(labelText: l10n.taxonomyLabel),
                          ),
                          TextField(
                            key: Key('taxonomy.row.$n.description'),
                            controller: row.description,
                            decoration: InputDecoration(labelText: l10n.taxonomyDescription),
                          ),
                          if (!row.fresh &&
                              categoryLabel(l10n, row.key.text, const []) != row.key.text)
                            Text(
                              l10n.taxonomyTranslatedAs(
                                categoryLabel(l10n, row.key.text, const []),
                              ),
                              style: theme.textTheme.bodySmall,
                            ),
                        ],
                      ),
                      actions: [
                        IconButton(
                          key: Key('taxonomy.row.$n.up'),
                          tooltip: l10n.taxonomyMoveUp,
                          onPressed: n == 0
                              ? null
                              : () => setState(() => rows.insert(n - 1, rows.removeAt(n))),
                          icon: const Icon(Icons.arrow_upward),
                        ),
                        IconButton(
                          key: Key('taxonomy.row.$n.remove'),
                          tooltip: l10n.taxonomyRemove,
                          onPressed: () => setState(() => rows.removeAt(n).dispose()),
                          icon: const Icon(Icons.delete_outline),
                        ),
                      ],
                    ),
                  ),
              Padding(
                padding: const EdgeInsets.fromLTRB(
                  SfmTokens.space4,
                  SfmTokens.space6,
                  SfmTokens.space4,
                  SfmTokens.space2,
                ),
                child: Text(l10n.taxonomyReanalyzeHelp),
              ),
              Padding(
                padding: const EdgeInsets.symmetric(horizontal: SfmTokens.space4),
                child: Align(
                  alignment: AlignmentDirectional.centerStart,
                  child: OutlinedButton(
                    key: const Key('taxonomy.reanalyze'),
                    onPressed: () => unawaited(
                      reanalyzeFilesFlow(context, ref.read(analysisRepositoryProvider)),
                    ),
                    child: Text(l10n.reanalyzeAction),
                  ),
                ),
              ),
            ],
          ),
        ),
      ),
    );
  }
}
