// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../l10n/sfm_localizations.dart';
import '../../screens/error_messages.dart';
import '../../widgets/system_back.dart';
import '../admin_sections_bar.dart';
import '../labels.dart';
import 'ai_admin_screen.dart';
import 'confirm_dialogs.dart';

/// The usage of the last [days] days, today included, by the server's (UTC) days.
final _usageProvider = FutureProvider.autoDispose.family<SfmAiUsageReport, int>((ref, days) {
  final now = ref.read(clockProvider)().toUtc();
  final to = DateTime.utc(now.year, now.month, now.day);
  return ref
      .watch(aiAdminRepositoryProvider)
      .usage(
        from: to.subtract(Duration(days: days - 1)),
        to: to,
      );
});

/// /admin/usage: today's budgets and the use of the AI by day, over 7 or 30 days.
class UsageScreen extends ConsumerStatefulWidget {
  const UsageScreen({super.key});

  @override
  ConsumerState<UsageScreen> createState() => _UsageScreenState();
}

class _UsageScreenState extends ConsumerState<UsageScreen> {
  int _days = 30;

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final theme = Theme.of(context);
    final locale = Localizations.localeOf(context).toLanguageTag();
    final number = NumberFormat.decimalPattern(locale);
    final connections = ref.watch(aiConnectionsProvider).value ?? const <SfmAiConnection>[];
    final models = ref.watch(aiModelsProvider).value ?? const <SfmAiModel>[];
    String connectionName(String id) =>
        connections.where((c) => c.id == id).firstOrNull?.name ?? id;
    String modelName(String id) => models.where((m) => m.id == id).firstOrNull?.name ?? id;
    String amount(SfmBudgetMode mode, double value) => mode == SfmBudgetMode.cost
        ? l10n.usageCost(formatCost(value, locale))
        : number.format(value);
    Widget heading(String text) => Padding(
      padding: const EdgeInsets.fromLTRB(
        SfmTokens.space4,
        SfmTokens.space6,
        SfmTokens.space4,
        SfmTokens.space2,
      ),
      child: Text(text, style: theme.textTheme.titleMedium),
    );
    final usage = ref.watch(_usageProvider(_days));
    final report = usage.value;
    final days = <DateTime, List<SfmAiUsageRow>>{};
    for (final row in report?.rows ?? const <SfmAiUsageRow>[]) {
      days.putIfAbsent(row.day, () => []).add(row);
    }
    final order = days.keys.toList()..sort((a, b) => b.compareTo(a));
    return SystemBack(
      onBack: () => context.go('/home'),
      child: Scaffold(
        appBar: AppBar(title: Text(l10n.adminSectionUsage)),
        body: ListView(
          padding: const EdgeInsets.only(bottom: SfmTokens.space8),
          children: [
            const AdminSectionsBar(current: '/admin/usage'),
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: SfmTokens.space4),
              child: Align(
                alignment: AlignmentDirectional.centerStart,
                child: SegmentedButton<int>(
                  key: const Key('usage.range'),
                  segments: [
                    ButtonSegment(value: 7, label: Text(l10n.usageRange7)),
                    ButtonSegment(value: 30, label: Text(l10n.usageRange30)),
                  ],
                  selected: {_days},
                  onSelectionChanged: (choice) => setState(() => _days = choice.single),
                ),
              ),
            ),
            if (usage case AsyncError(:final error))
              SfmErrorView(
                title: messageForError(l10n, error),
                retryLabel: l10n.actionRetry,
                onRetry: () => ref.invalidate(_usageProvider(_days)),
              ),
            if (report != null) ...[
              heading(l10n.usageBudgetsTitle),
              for (final budget in report.budgets)
                ListTile(
                  key: Key('usage.budget.${budget.connectionId}.${budget.role.name}'),
                  title: Text(
                    '${connectionName(budget.connectionId)} · ${roleTitle(l10n, budget.role)}',
                  ),
                  subtitle: Column(
                    crossAxisAlignment: CrossAxisAlignment.stretch,
                    spacing: SfmTokens.space1,
                    children: [
                      Text(switch (budget.limit) {
                        // The contract sends a limit only with units or cost.
                        final limit? => l10n.usageBudgetUsed(
                          amount(budget.mode, budget.used),
                          amount(budget.mode, limit),
                        ),
                        _ => l10n.usageBudgetUnlimited(amount(budget.mode, budget.used)),
                      }),
                      if (budget.limit case final limit? when limit > 0)
                        LinearProgressIndicator(value: (budget.used / limit).clamp(0.0, 1.0)),
                      if (budget.exhausted)
                        Text(
                          l10n.usageBudgetExhausted,
                          style: TextStyle(color: theme.colorScheme.error),
                        ),
                    ],
                  ),
                ),
              heading(l10n.usageRowsTitle),
              if (order.isEmpty)
                Padding(
                  padding: const EdgeInsets.symmetric(horizontal: SfmTokens.space4),
                  child: Text(l10n.usageEmpty),
                ),
              for (final day in order) ...[
                Padding(
                  padding: const EdgeInsets.fromLTRB(
                    SfmTokens.space4,
                    SfmTokens.space2,
                    SfmTokens.space4,
                    0,
                  ),
                  child: Text(
                    DateFormat.yMMMd(locale).format(day),
                    style: theme.textTheme.labelLarge,
                  ),
                ),
                for (final row in days[day]!)
                  ListTile(
                    title: Text(
                      '${roleTitle(l10n, row.role)} · ${connectionName(row.connectionId)} · '
                      '${modelName(row.modelId)}',
                    ),
                    subtitle: Wrap(
                      spacing: SfmTokens.space3,
                      children: [
                        Text(l10n.usageRequests(row.requests)),
                        Text(switch (row.role) {
                          SfmAiRole.asr => l10n.usageAudio(
                            NumberFormat('0.0', locale).format(row.audioSeconds),
                          ),
                          SfmAiRole.rerank => l10n.usageDocuments(row.documents),
                          _ => l10n.usageTokens(
                            number.format(row.inputTokens),
                            number.format(row.outputTokens),
                          ),
                        }),
                        Text(l10n.usageCost(formatCost(row.estimatedCost, locale))),
                        Text(row.background ? l10n.usageBackground : l10n.usageInteractive),
                      ],
                    ),
                  ),
              ],
            ],
          ],
        ),
      ),
    );
  }
}
