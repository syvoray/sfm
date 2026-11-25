// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/sfm_core.dart';

import '../../l10n/sfm_localizations.dart';
import '../labels.dart';
import 'confirm_dialogs.dart';

/// Preview, external confirmation when needed, estimate confirmation when needed, then bind
/// (which runs the capability test). Null when the admin cancelled; a refused bind (probe_failed
/// and the others) throws SfmApiException.
Future<SfmAiRoleBinding?> bindRole(
  BuildContext context,
  AiAdminRepository repo,
  SfmAiRole role,
  String modelId,
) async {
  final preview = await repo.preview(role, modelId);
  if (!context.mounted) {
    return null;
  }
  if (preview.needsExternalConfirmation) {
    final (connection, preset) = await _connectionOf(repo, modelId);
    if (!context.mounted) {
      return null;
    }
    final confirmed = connection != null && preset != null && !connection.externalConfirmed
        // The connection is not confirmed yet: its confirmation, with the budgets the server
        // wants first, covers this binding too.
        ? await confirmConnectionIfExternal(context, repo, connection, preset)
        : await confirmExternalProvider(
            context,
            provider: preset?.name ?? preview.provider,
            sends: preview.sends,
          );
    if (!confirmed) {
      return null;
    }
  }
  if (!context.mounted) {
    return null;
  }
  final estimate = preview.estimate;
  if (preview.needsEstimateConfirmation &&
      !await confirmEstimate(
        context,
        calls: estimate.calls,
        units: estimate.units,
        unit: estimate.unit,
        cost: estimate.cost,
        exceedsBudget: estimate.exceedsBudget,
      )) {
    return null;
  }
  return repo.bind(
    role,
    modelId,
    confirmExternal: preview.needsExternalConfirmation,
    confirmEstimate: preview.needsEstimateConfirmation,
  );
}

/// The connection a model belongs to and its preset; the preset names the provider the model
/// leaves for ("OpenRouter"), as a connection's own name may say more ("OpenRouter · chat+vision").
Future<(SfmAiConnection?, SfmAiPreset?)> _connectionOf(
  AiAdminRepository repo,
  String modelId,
) async {
  final model = (await repo.models()).where((m) => m.id == modelId).firstOrNull;
  final connection = (await repo.connections())
      .where((c) => c.id == model?.connectionId)
      .firstOrNull;
  final preset = (await repo.presets()).where((p) => p.id == connection?.presetId).firstOrNull;
  return (connection, preset);
}

/// After creating or editing a connection: when it is external and not confirmed, asks (the
/// preset's roles and what they send, and the budgets) and confirms it. False when the admin
/// cancelled.
Future<bool> confirmConnectionIfExternal(
  BuildContext context,
  AiAdminRepository repo,
  SfmAiConnection connection,
  SfmAiPreset preset,
) async {
  if (connection.locality != SfmAiLocality.external || connection.externalConfirmed) {
    return true;
  }
  final l10n = SfmLocalizations.of(context);
  final roles = [
    for (final role in SfmAiRole.values)
      if (preset.roles.containsKey(role)) role,
  ];
  final budgets = await showDialog<Map<SfmAiRole, SfmAiBudget>>(
    context: context,
    builder: (context) => ExternalDialog(
      provider: preset.name,
      lines: [
        for (final role in roles)
          l10n.aiExternalRoleSends(
            roleTitle(l10n, role),
            [for (final kind in aiDataSentBy(role)) dataKindText(l10n, kind)].join(', '),
          ),
      ],
      budgetRoles: roles,
      initialBudgets: connection.budgets,
    ),
  );
  if (budgets == null) {
    return false;
  }
  await repo.updateConnection(
    connection.id,
    SfmAiConnectionInput(confirmExternal: true, budgets: budgets),
  );
  return true;
}
