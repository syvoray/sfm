// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:intl/intl.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/sfm_api.dart' show SfmApiException;
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../l10n/sfm_localizations.dart';
import '../../screens/error_messages.dart';
import '../labels.dart';

/// The admin's errors: probe_failed (with its detail), external_denied, budget_required,
/// connection_in_use, model_in_use, discovery_unsupported and discovery_failed get their own
/// text; anything else messageForError.
String aiAdminErrorText(SfmLocalizations l10n, Object error) => switch (error) {
  SfmApiException(code: 'probe_failed', :final detail) => l10n.aiBindProbeFailed(detail ?? ''),
  SfmApiException(code: 'external_denied') => l10n.aiExternalDeniedError,
  SfmApiException(code: 'budget_required') => l10n.aiBudgetRequired,
  SfmApiException(code: 'connection_in_use') => l10n.aiConnectionInUse,
  SfmApiException(code: 'model_in_use') => l10n.aiModelInUse,
  SfmApiException(code: 'discovery_unsupported') => l10n.aiDiscoveryUnsupported,
  SfmApiException(code: 'discovery_failed') => l10n.aiDiscoveryFailed,
  SfmApiException(code: 'price_unknown') => l10n.aiPriceUnknown,
  _ => messageForError(l10n, error),
};

/// Costs: two to four decimals in the locale.
String formatCost(double cost, String locale) => NumberFormat('#,##0.00##', locale).format(cost);

/// What an external provider receives (the data kinds, the "local may forward" caveat) and a
/// checkbox that must be ticked (Key('confirm.understood')); true only on confirm
/// (Key('confirm.accept')).
Future<bool> confirmExternalProvider(
  BuildContext context, {
  required String provider,
  required List<SfmAiDataKind> sends,
}) async {
  final l10n = SfmLocalizations.of(context);
  final confirmed = await showDialog<Map<SfmAiRole, SfmAiBudget>>(
    context: context,
    builder: (context) => ExternalDialog(
      provider: provider,
      lines: [for (final kind in sends) dataKindText(l10n, kind)],
    ),
  );
  return confirmed != null;
}

/// The confirmation of an external provider: what it receives, the caveat about local machines
/// that forward, the daily budgets when [budgetRoles] is given, and the understood box. Pops with
/// the budgets (empty without [budgetRoles]) on confirm, nothing otherwise.
class ExternalDialog extends StatefulWidget {
  const ExternalDialog({
    super.key,
    required this.provider,
    required this.lines,
    this.budgetRoles,
    this.initialBudgets = const {},
  });

  final String provider;
  final List<String> lines;
  final List<SfmAiRole>? budgetRoles;
  final Map<SfmAiRole, SfmAiBudget> initialBudgets;

  @override
  State<ExternalDialog> createState() => _ExternalDialogState();
}

class _ExternalDialogState extends State<ExternalDialog> {
  bool _understood = false;
  Map<SfmAiRole, SfmAiBudget>? _budgets = const {};

  @override
  void initState() {
    super.initState();
    if (widget.budgetRoles case final roles?) {
      // Until every role has its choice; budgets chosen before (a connection confirmed again)
      // count as chosen.
      _budgets = BudgetEditor.complete(roles, widget.initialBudgets);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final theme = Theme.of(context);
    final roles = widget.budgetRoles;
    final budgets = _budgets;
    return AlertDialog(
      title: Text(l10n.aiExternalTitle(widget.provider)),
      content: SizedBox(
        width: 560,
        child: SingleChildScrollView(
          child: Column(
            mainAxisSize: MainAxisSize.min,
            crossAxisAlignment: CrossAxisAlignment.stretch,
            spacing: SfmTokens.space2,
            children: [
              Text(l10n.aiExternalBody(widget.provider)),
              for (final line in widget.lines) Text('• $line'),
              if (roles != null) ...[
                const SizedBox(height: SfmTokens.space2),
                Text(l10n.aiExternalBudgets, style: theme.textTheme.titleSmall),
                BudgetEditor(
                  roles: roles,
                  initial: widget.initialBudgets,
                  onChanged: (value) => setState(() => _budgets = value),
                ),
              ],
              Text(
                l10n.aiLocalCaveat,
                style: theme.textTheme.bodySmall?.copyWith(
                  color: theme.colorScheme.onSurfaceVariant,
                ),
              ),
              CheckboxListTile(
                key: const Key('confirm.understood'),
                contentPadding: EdgeInsets.zero,
                value: _understood,
                onChanged: (value) => setState(() => _understood = value ?? false),
                title: Text(l10n.aiExternalUnderstood),
                controlAffinity: ListTileControlAffinity.leading,
              ),
            ],
          ),
        ),
      ),
      actions: [
        TextButton(onPressed: () => Navigator.of(context).pop(), child: Text(l10n.actionCancel)),
        FilledButton(
          key: const Key('confirm.accept'),
          onPressed: _understood && budgets != null
              ? () => Navigator.of(context).pop(budgets)
              : null,
          child: Text(l10n.aiConnectionConfirm),
        ),
      ],
    );
  }
}

/// The estimate before mass work: calls, units in their unit, the cost when known and the
/// over-budget warning.
Future<bool> confirmEstimate(
  BuildContext context, {
  required int calls,
  required double units,
  required SfmAiUnit unit,
  double? cost,
  bool exceedsBudget = false,
}) async {
  final l10n = SfmLocalizations.of(context);
  final locale = Localizations.localeOf(context).toLanguageTag();
  final amount = NumberFormat.decimalPattern(locale).format(units);
  final go = await showDialog<bool>(
    context: context,
    builder: (context) => AlertDialog(
      title: Text(l10n.aiEstimateTitle),
      content: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.start,
        spacing: SfmTokens.space2,
        children: [
          Text(l10n.aiEstimateCalls(calls)),
          Text(switch (unit) {
            SfmAiUnit.tokens => l10n.aiEstimateTokens(amount),
            SfmAiUnit.audioSeconds => l10n.aiEstimateAudio(amount),
            SfmAiUnit.documents => l10n.aiEstimateDocuments(amount),
          }),
          Text(
            cost == null
                ? l10n.aiEstimateCostUnknown
                : l10n.aiEstimateCost(formatCost(cost, locale)),
          ),
          if (exceedsBudget)
            SfmBanner(
              message: l10n.aiEstimateOverBudget,
              tone: SfmTone.warning,
              icon: Icons.savings_outlined,
            ),
        ],
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(context).pop(false),
          child: Text(l10n.actionCancel),
        ),
        FilledButton(
          onPressed: () => Navigator.of(context).pop(true),
          child: Text(l10n.aiEstimateStart),
        ),
      ],
    ),
  );
  return go == true;
}

/// Before a mass reanalysis (contract §4.14, spec §9.6): files, calls and input tokens of the
/// estimate, that hand corrections stay and, when the chat model is external, that the files'
/// content goes to its provider. True only on Start (Key('reanalyze.accept')).
Future<bool> confirmReanalysis(BuildContext context, SfmReanalyzeEstimate estimate) async {
  final l10n = SfmLocalizations.of(context);
  final locale = Localizations.localeOf(context).toLanguageTag();
  final go = await showDialog<bool>(
    context: context,
    builder: (context) => AlertDialog(
      title: Text(l10n.reanalyzeTitle(estimate.files)),
      content: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        spacing: SfmTokens.space2,
        children: [
          Text(
            l10n.reanalyzeCost(
              estimate.calls,
              NumberFormat.decimalPattern(locale).format(estimate.inputTokens),
            ),
          ),
          Text(l10n.reanalyzeKeepsCorrections),
          if (estimate.external)
            SfmBanner(
              message: l10n.reanalyzeExternal,
              tone: SfmTone.warning,
              icon: Icons.cloud_outlined,
            ),
        ],
      ),
      actions: [
        TextButton(
          onPressed: () => Navigator.of(context).pop(false),
          child: Text(l10n.actionCancel),
        ),
        FilledButton(
          key: const Key('reanalyze.accept'),
          onPressed: () => Navigator.of(context).pop(true),
          child: Text(l10n.aiEstimateStart),
        ),
      ],
    ),
  );
  return go == true;
}

/// "Reanalyze files": the dry-run estimate first, every time; no matching file ->
/// reanalyzeNothing and nothing else; otherwise confirmReanalysis and, confirmed, the same request
/// with dry_run false and reanalyzeQueued. Messages go to a SnackBar after hideCurrentSnackBar;
/// errors through aiAdminErrorText.
Future<void> reanalyzeFilesFlow(
  BuildContext context,
  AnalysisRepository repo, {
  String? category,
}) async {
  final l10n = SfmLocalizations.of(context);
  final messenger = ScaffoldMessenger.of(context);
  void say(String message) => messenger
    ..hideCurrentSnackBar()
    ..showSnackBar(SnackBar(content: Text(message)));
  try {
    final estimate = await repo.reanalyzeFiles(category: category, dryRun: true);
    if (!context.mounted) {
      return;
    }
    if (estimate.files == 0) {
      say(l10n.reanalyzeNothing);
      return;
    }
    if (!await confirmReanalysis(context, estimate)) {
      return;
    }
    final queued = await repo.reanalyzeFiles(category: category, dryRun: false);
    say(l10n.reanalyzeQueued(queued.queued ?? queued.files));
  } on Exception catch (e) {
    say(aiAdminErrorText(l10n, e));
  }
}

/// Daily budget per role (spec §9.6): mode unlimited/units/cost (`Key('budget.<role>.mode')`)
/// and the limit (`Key('budget.<role>.limit')`); every role needs an explicit choice, and a
/// limited mode a positive limit, before onChanged reports a complete map.
class BudgetEditor extends StatefulWidget {
  const BudgetEditor({
    super.key,
    required this.roles,
    this.initial = const {},
    required this.onChanged,
  });

  final List<SfmAiRole> roles;
  final Map<SfmAiRole, SfmAiBudget> initial;

  /// Null while any role has no choice.
  final void Function(Map<SfmAiRole, SfmAiBudget>? budgets) onChanged;

  /// [budgets] for [roles] when every role has a choice, a limited one with a positive limit.
  static Map<SfmAiRole, SfmAiBudget>? complete(
    List<SfmAiRole> roles,
    Map<SfmAiRole, SfmAiBudget> budgets,
  ) {
    final chosen = <SfmAiRole, SfmAiBudget>{};
    for (final role in roles) {
      final budget = budgets[role];
      if (budget == null || budget.mode != SfmBudgetMode.unlimited && !((budget.limit ?? 0) > 0)) {
        return null;
      }
      chosen[role] = budget;
    }
    return chosen;
  }

  @override
  State<BudgetEditor> createState() => _BudgetEditorState();
}

class _BudgetEditorState extends State<BudgetEditor> {
  late final Map<SfmAiRole, SfmBudgetMode?> _modes = {
    for (final role in widget.roles) role: widget.initial[role]?.mode,
  };

  /// The limits as the language writes numbers: "100.000" is a hundred thousand in Portuguese.
  late NumberFormat _numbers;
  Map<SfmAiRole, TextEditingController>? _limitFields;

  Map<SfmAiRole, TextEditingController> get _limits => _limitFields!;

  @override
  void didChangeDependencies() {
    super.didChangeDependencies();
    _numbers = NumberFormat.decimalPattern(Localizations.localeOf(context).toLanguageTag());
    _limitFields ??= {
      for (final role in widget.roles)
        role: TextEditingController(
          text: switch (widget.initial[role]?.limit) {
            final limit? => _numbers.format(limit),
            null => '',
          },
        ),
    };
  }

  @override
  void dispose() {
    for (final controller in _limits.values) {
      controller.dispose();
    }
    super.dispose();
  }

  double? _parse(String text) {
    try {
      return _numbers.parse(text.trim()).toDouble();
    } on FormatException {
      return null;
    }
  }

  void _report() {
    final budgets = <SfmAiRole, SfmAiBudget>{};
    for (final role in widget.roles) {
      final mode = _modes[role];
      if (mode == null) {
        return widget.onChanged(null);
      }
      if (mode == SfmBudgetMode.unlimited) {
        budgets[role] = const SfmAiBudget(SfmBudgetMode.unlimited);
        continue;
      }
      final limit = _parse(_limits[role]!.text);
      if (limit == null || limit <= 0) {
        return widget.onChanged(null);
      }
      budgets[role] = SfmAiBudget(mode, limit: limit);
    }
    widget.onChanged(budgets);
  }

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      spacing: SfmTokens.space2,
      children: [
        for (final role in widget.roles) ...[
          Text(roleTitle(l10n, role), style: Theme.of(context).textTheme.labelLarge),
          SegmentedButton<SfmBudgetMode>(
            key: Key('budget.${role.name}.mode'),
            emptySelectionAllowed: true,
            showSelectedIcon: false,
            segments: [
              ButtonSegment(value: SfmBudgetMode.unlimited, label: Text(l10n.budgetUnlimited)),
              ButtonSegment(value: SfmBudgetMode.units, label: Text(l10n.budgetUnits)),
              ButtonSegment(value: SfmBudgetMode.cost, label: Text(l10n.budgetCost)),
            ],
            selected: {?_modes[role]},
            onSelectionChanged: (choice) {
              setState(() => _modes[role] = choice.firstOrNull);
              _report();
            },
          ),
          if (_modes[role] case SfmBudgetMode.units || SfmBudgetMode.cost)
            TextField(
              key: Key('budget.${role.name}.limit'),
              controller: _limits[role],
              keyboardType: const TextInputType.numberWithOptions(decimal: true),
              decoration: InputDecoration(labelText: l10n.budgetLimit),
              onChanged: (_) => _report(),
            ),
        ],
      ],
    );
  }
}
