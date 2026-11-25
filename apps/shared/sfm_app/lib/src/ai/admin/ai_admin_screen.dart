// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/sfm_api.dart' show SfmApiException;
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../l10n/sfm_localizations.dart';
import '../../widgets/system_back.dart';
import '../admin_sections_bar.dart';
import '../labels.dart';
import 'bind_flow.dart';
import 'confirm_dialogs.dart';
import 'connection_dialogs.dart';

// The lists of the page, read again after every write.
final _presetsProvider = FutureProvider.autoDispose<List<SfmAiPreset>>(
  (ref) => ref.watch(aiAdminRepositoryProvider).presets(),
);
final _rolesProvider = FutureProvider.autoDispose<List<SfmAiRoleBinding>>(
  (ref) => ref.watch(aiAdminRepositoryProvider).roles(),
);
final aiConnectionsProvider = FutureProvider.autoDispose<List<SfmAiConnection>>(
  (ref) => ref.watch(aiAdminRepositoryProvider).connections(),
);
final aiModelsProvider = FutureProvider.autoDispose<List<SfmAiModel>>(
  (ref) => ref.watch(aiAdminRepositoryProvider).models(),
);
final _settingsProvider = FutureProvider.autoDispose<SfmAiSettings>(
  (ref) => ref.watch(aiAdminRepositoryProvider).settings(),
);

/// Seconds with one decimal, as the locale writes them.
String formatSeconds(Duration duration, String locale) =>
    NumberFormat('0.0', locale).format(duration.inMilliseconds / 1000);

/// A capability test as a badge, passed with its latency or failed; [role] names the function
/// when a model is tested for several. An icon and not a glyph in the words: not every font has
/// a check mark.
Widget probeBadge(SfmLocalizations l10n, SfmAiProbe probe, String locale, {SfmAiRole? role}) {
  final passed = probe.outcome == SfmProbeOutcome.passed;
  final text = passed
      ? l10n.aiRoleTested(formatSeconds(probe.latency, locale))
      : l10n.aiRoleTestFailed;
  return SfmStatusBadge(
    label: role == null ? text : '${role.name}: $text',
    tone: passed ? SfmTone.success : SfmTone.danger,
    icon: passed ? Icons.check : Icons.close,
  );
}

/// /admin/ai: the setup assistant, the functions, the connections, the models and the
/// understanding of searches.
class AiAdminScreen extends ConsumerWidget {
  const AiAdminScreen({super.key});

  @override
  Widget build(BuildContext context, WidgetRef ref) => SystemBack(
    onBack: () => context.go('/home'),
    child: Scaffold(
      appBar: AppBar(title: Text(SfmLocalizations.of(context).adminSectionAi)),
      body: const _AiAdminBody(),
    ),
  );
}

class _AiAdminBody extends ConsumerStatefulWidget {
  const _AiAdminBody();

  @override
  ConsumerState<_AiAdminBody> createState() => _AiAdminBodyState();
}

class _AiAdminBodyState extends ConsumerState<_AiAdminBody> {
  /// A new chat model: until the page is left, the offer to reanalyze the files.
  bool _offerReanalysis = false;

  AiAdminRepository get _repo => ref.read(aiAdminRepositoryProvider);

  void _reload() => ref
    ..invalidate(_rolesProvider)
    ..invalidate(aiConnectionsProvider)
    ..invalidate(aiModelsProvider)
    ..invalidate(_settingsProvider)
    ..invalidate(aiStatusProvider);

  void _say(String message) => ScaffoldMessenger.of(context)
    ..hideCurrentSnackBar()
    ..showSnackBar(SnackBar(content: Text(message)));

  /// A write: a refusal in a SnackBar (aiAdminErrorText), the lists read again either way.
  Future<T?> _write<T>(Future<T> Function() action) async {
    final l10n = SfmLocalizations.of(context);
    try {
      return await action();
    } on Exception catch (e) {
      if (mounted) {
        _say(aiAdminErrorText(l10n, e));
      }
      return null;
    } finally {
      if (mounted) {
        _reload();
      }
    }
  }

  Future<bool> _sure(String question, String yes) async =>
      await showDialog<bool>(
        context: context,
        builder: (context) => AlertDialog(
          content: Text(question),
          actions: [
            TextButton(
              onPressed: () => Navigator.of(context).pop(false),
              child: Text(SfmLocalizations.of(context).actionCancel),
            ),
            FilledButton(onPressed: () => Navigator.of(context).pop(true), child: Text(yes)),
          ],
        ),
      ) ??
      false;

  Future<void> _change(
    SfmAiRole role,
    List<SfmAiModel> models,
    List<SfmAiConnection> connections,
  ) async {
    final l10n = SfmLocalizations.of(context);
    final candidates = [
      for (final m in models)
        if (m.roles.contains(role)) m,
    ];
    final chosen = await showDialog<SfmAiModel>(
      context: context,
      builder: (context) => SimpleDialog(
        title: Text(roleTitle(l10n, role)),
        children: [
          if (candidates.isEmpty)
            Padding(
              padding: const EdgeInsets.symmetric(horizontal: SfmTokens.space6),
              child: Text(l10n.aiRoleNoModels),
            ),
          for (final m in candidates)
            SimpleDialogOption(
              onPressed: () => Navigator.of(context).pop(m),
              child: ListTile(
                title: Text(m.name),
                subtitle: Text(
                  connections.where((c) => c.id == m.connectionId).firstOrNull?.name ??
                      m.connectionId,
                ),
              ),
            ),
        ],
      ),
    );
    if (chosen == null || !mounted) {
      return;
    }
    final ingestion = ref.read(serverInfoProvider).value?.features.contains('ingestion') ?? false;
    final bound = await _write(() => bindRole(context, _repo, role, chosen.id));
    if (bound != null && role == SfmAiRole.chat && ingestion && mounted) {
      setState(() => _offerReanalysis = true);
    }
  }

  Future<void> _probe(SfmAiRole role, String modelId) async {
    final l10n = SfmLocalizations.of(context);
    final locale = Localizations.localeOf(context).toLanguageTag();
    final probe = await _write(() => _repo.probe(modelId, role));
    if (probe != null && mounted) {
      _say(
        probe.outcome == SfmProbeOutcome.passed
            ? l10n.aiProbePassed(formatSeconds(probe.latency, locale))
            : l10n.aiProbeFailed(probe.error),
      );
    }
  }

  Future<void> _unbind(SfmAiRole role) async {
    final l10n = SfmLocalizations.of(context);
    if (await _sure(l10n.aiRoleUnbindConfirm(role.name), l10n.aiRoleUnbind)) {
      await _write(() => _repo.unbind(role));
    }
  }

  Future<void> _addConnection(List<SfmAiPreset> presets) async {
    final input = await showConnectionDialog(context, presets: presets);
    if (input == null || !mounted) {
      return;
    }
    await _write(() async {
      final created = await _repo.createConnection(input);
      final preset = presets.firstWhere((p) => p.id == created.presetId);
      if (mounted) {
        await confirmConnectionIfExternal(context, _repo, created, preset);
      }
    });
  }

  Future<void> _editConnection(SfmAiConnection connection, List<SfmAiPreset> presets) async {
    final input = await showConnectionDialog(context, presets: presets, editing: connection);
    if (input == null || !mounted) {
      return;
    }
    await _write(() async {
      final updated = await _repo.updateConnection(connection.id, input);
      final preset = presets.firstWhere((p) => p.id == updated.presetId);
      if (mounted) {
        await confirmConnectionIfExternal(context, _repo, updated, preset);
      }
    });
  }

  Future<void> _budgets(SfmAiConnection connection, SfmAiPreset preset) async {
    final l10n = SfmLocalizations.of(context);
    final roles = [
      for (final role in SfmAiRole.values)
        if (preset.roles.containsKey(role)) role,
    ];
    Map<SfmAiRole, SfmAiBudget>? edited;
    final save = await showDialog<bool>(
      context: context,
      builder: (context) => StatefulBuilder(
        builder: (context, setState) => AlertDialog(
          title: Text(l10n.aiConnectionBudgets),
          content: SizedBox(
            width: 520,
            child: SingleChildScrollView(
              child: BudgetEditor(
                roles: roles,
                initial: connection.budgets,
                onChanged: (value) => setState(() => edited = value),
              ),
            ),
          ),
          actions: [
            TextButton(
              onPressed: () => Navigator.of(context).pop(false),
              child: Text(l10n.actionCancel),
            ),
            FilledButton(
              key: const Key('budgets.save'),
              onPressed: edited == null ? null : () => Navigator.of(context).pop(true),
              child: Text(l10n.actionSave),
            ),
          ],
        ),
      ),
    );
    final budgets = edited;
    if (save == true && budgets != null) {
      await _write(
        () => _repo.updateConnection(connection.id, SfmAiConnectionInput(budgets: budgets)),
      );
    }
  }

  Future<void> _discover(SfmAiConnection connection, SfmAiPreset preset) async {
    final l10n = SfmLocalizations.of(context);
    List<SfmAiDiscoveredModel> found;
    try {
      found = await _repo.discover(connection.id);
    } on SfmApiException catch (e) {
      if (!mounted) {
        return;
      }
      _say(aiAdminErrorText(l10n, e));
      if (e.code == 'discovery_unsupported') {
        await _register(connection, preset);
      }
      return;
    }
    if (!mounted) {
      return;
    }
    final chosen = await showDialog<SfmAiDiscoveredModel>(
      context: context,
      builder: (context) => SimpleDialog(
        title: Text(l10n.aiConnectionDiscover),
        children: [
          for (final model in found)
            ListTile(
              key: Key('discovered.${model.name}'),
              title: Text(model.name),
              subtitle: Text([for (final role in model.roles) role.name].join(', ')),
              trailing: Text(model.registered ? l10n.aiModelAdded : l10n.aiModelAdd),
              enabled: !model.registered,
              onTap: () => Navigator.of(context).pop(model),
            ),
        ],
      ),
    );
    if (chosen != null) {
      await _write(
        () => _repo.registerModel(
          connectionId: connection.id,
          name: chosen.name,
          roles: chosen.roles,
        ),
      );
    }
  }

  Future<void> _register(SfmAiConnection connection, SfmAiPreset preset) async {
    final model = await showModelDialog(context, preset: preset);
    if (model != null) {
      final (name, roles) = model;
      await _write(
        () => _repo.registerModel(connectionId: connection.id, name: name, roles: roles),
      );
    }
  }

  Future<void> _deleteConnection(SfmAiConnection connection) async {
    final l10n = SfmLocalizations.of(context);
    if (await _sure(l10n.aiConnectionDeleteConfirm(connection.name), l10n.aiConnectionDelete)) {
      await _write(() => _repo.deleteConnection(connection.id));
    }
  }

  Future<void> _deleteModel(SfmAiModel model) async {
    final l10n = SfmLocalizations.of(context);
    if (await _sure(model.name, l10n.aiConnectionDelete)) {
      await _write(() => _repo.deleteModel(model.id));
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final theme = Theme.of(context);
    final roles = ref.watch(_rolesProvider);
    final connections = ref.watch(aiConnectionsProvider).value ?? const <SfmAiConnection>[];
    final models = ref.watch(aiModelsProvider).value ?? const <SfmAiModel>[];
    final presets = ref.watch(_presetsProvider).value ?? const <SfmAiPreset>[];
    final settings = ref.watch(_settingsProvider).value;
    SfmAiPreset? presetOf(SfmAiConnection c) =>
        presets.where((p) => p.id == c.presetId).firstOrNull;
    Widget heading(String text) => Padding(
      padding: const EdgeInsets.fromLTRB(
        SfmTokens.space4,
        SfmTokens.space6,
        SfmTokens.space4,
        SfmTokens.space2,
      ),
      child: Text(text, style: theme.textTheme.titleMedium),
    );
    final chatBinding = roles.value?.where((b) => b.role == SfmAiRole.chat).firstOrNull;
    final chatExternal = chatBinding?.status.locality == SfmAiLocality.external;
    return ListView(
      padding: const EdgeInsets.only(bottom: SfmTokens.space8),
      children: [
        const AdminSectionsBar(current: '/admin/ai'),
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: SfmTokens.space4),
          child: Align(
            alignment: AlignmentDirectional.centerStart,
            child: FilledButton.tonalIcon(
              key: const Key('ai.setup'),
              onPressed: () => context.go('/admin/ai/setup'),
              icon: const Icon(Icons.auto_fix_high),
              label: Text(l10n.aiAdminSetup),
            ),
          ),
        ),
        if (_offerReanalysis)
          Padding(
            padding: const EdgeInsets.fromLTRB(
              SfmTokens.space4,
              SfmTokens.space4,
              SfmTokens.space4,
              0,
            ),
            child: SfmBanner(
              key: const Key('ai.reanalyzeBanner'),
              message: l10n.aiReanalyzeOffer,
              tone: SfmTone.ai,
              icon: Icons.auto_awesome,
              actions: [
                TextButton(
                  key: const Key('ai.reanalyze'),
                  onPressed: () =>
                      unawaited(reanalyzeFilesFlow(context, ref.read(analysisRepositoryProvider))),
                  child: Text(l10n.reanalyzeAction),
                ),
              ],
            ),
          ),
        heading(l10n.aiRolesTitle),
        for (final binding in roles.value ?? const <SfmAiRoleBinding>[])
          _RoleRow(
            binding: binding,
            model: models.where((m) => m.id == binding.modelId).firstOrNull,
            onChange: () => unawaited(_change(binding.role, models, connections)),
            onTest: binding.modelId == null
                ? null
                : () => unawaited(_probe(binding.role, binding.modelId!)),
            onUnbind: binding.modelId == null ? null : () => unawaited(_unbind(binding.role)),
          ),
        heading(l10n.aiConnectionsTitle),
        for (final c in connections)
          _ConnectionRow(
            connection: c,
            preset: presetOf(c),
            models: models.where((m) => m.connectionId == c.id).length,
            onConfirm: () {
              final preset = presetOf(c);
              if (preset != null) {
                unawaited(_write(() => confirmConnectionIfExternal(context, _repo, c, preset)));
              }
            },
            onAction: (action) {
              final preset = presetOf(c);
              switch (action) {
                case _ConnectionAction.edit:
                  unawaited(_editConnection(c, presets));
                case _ConnectionAction.budgets when preset != null:
                  unawaited(_budgets(c, preset));
                case _ConnectionAction.discover when preset != null:
                  unawaited(_discover(c, preset));
                case _ConnectionAction.delete:
                  unawaited(_deleteConnection(c));
                case _ConnectionAction.budgets || _ConnectionAction.discover:
                  break; // a preset this app does not know
              }
            },
          ),
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: SfmTokens.space4),
          child: Align(
            alignment: AlignmentDirectional.centerStart,
            child: TextButton.icon(
              key: const Key('ai.connection.add'),
              onPressed: () => unawaited(_addConnection(presets)),
              icon: const Icon(Icons.add_link),
              label: Text(l10n.aiConnectionAdd),
            ),
          ),
        ),
        heading(l10n.aiModelsTitle),
        for (final m in models)
          _ModelRow(
            model: m,
            onTest: () async {
              for (final role in SfmAiRole.values) {
                if (m.roles.contains(role)) {
                  await _probe(role, m.id);
                }
              }
            },
            onRegister: () {
              final connection = connections.where((c) => c.id == m.connectionId).firstOrNull;
              final preset = connection == null ? null : presetOf(connection);
              if (connection != null && preset != null) {
                unawaited(_register(connection, preset));
              }
            },
            onDelete: () => unawaited(_deleteModel(m)),
          ),
        heading(l10n.aiQueryTitle),
        if (settings != null)
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: SfmTokens.space4),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              spacing: SfmTokens.space2,
              children: [
                SegmentedButton<SfmQueryUnderstanding>(
                  key: const Key('ai.qu'),
                  segments: [
                    ButtonSegment(value: SfmQueryUnderstanding.auto, label: Text(l10n.aiQueryAuto)),
                    ButtonSegment(value: SfmQueryUnderstanding.on, label: Text(l10n.aiQueryOn)),
                    ButtonSegment(value: SfmQueryUnderstanding.off, label: Text(l10n.aiQueryOff)),
                  ],
                  selected: {settings.queryUnderstanding},
                  onSelectionChanged: (choice) =>
                      unawaited(_write(() => _repo.setQueryUnderstanding(choice.single))),
                ),
                Text(settings.effective ? l10n.aiQueryNowOn : l10n.aiQueryNowOff),
                Text(
                  l10n.aiQueryExplain,
                  style: theme.textTheme.bodySmall?.copyWith(
                    color: theme.colorScheme.onSurfaceVariant,
                  ),
                ),
                if (chatExternal && settings.effective)
                  SfmBanner(
                    message: l10n.aiQueryExternalWarning,
                    tone: SfmTone.warning,
                    icon: Icons.cloud_outlined,
                  ),
              ],
            ),
          ),
      ],
    );
  }
}

class _RoleRow extends StatelessWidget {
  const _RoleRow({
    required this.binding,
    required this.model,
    required this.onChange,
    required this.onTest,
    required this.onUnbind,
  });

  final SfmAiRoleBinding binding;
  final SfmAiModel? model;
  final VoidCallback onChange;
  final VoidCallback? onTest;
  final VoidCallback? onUnbind;

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final locale = Localizations.localeOf(context).toLanguageTag();
    final role = binding.role;
    final status = binding.status;
    final probe = model?.probes[role];
    return ListTile(
      key: Key('ai.role.${role.name}'),
      title: Text('${role.name} · ${roleTitle(l10n, role)}'),
      subtitle: Wrap(
        spacing: SfmTokens.space2,
        runSpacing: SfmTokens.space1,
        crossAxisAlignment: WrapCrossAlignment.center,
        children: [
          Text(
            status.bound
                ? l10n.aiStatusProviderModel(status.provider, status.model)
                : l10n.aiRoleUnbound,
          ),
          SfmStatusBadge(
            label: status.available
                ? l10n.aiStatusAvailable
                : roleReasonText(l10n, status.reason ?? ''),
            tone: status.available ? SfmTone.success : SfmTone.warning,
          ),
          if (status.bound && probe != null) probeBadge(l10n, probe, locale),
        ],
      ),
      trailing: Wrap(
        spacing: SfmTokens.space1,
        children: [
          IconButton(
            key: Key('ai.role.${role.name}.change'),
            tooltip: l10n.aiRoleChange,
            onPressed: onChange,
            icon: const Icon(Icons.swap_horiz),
          ),
          if (onTest != null)
            IconButton(
              key: Key('ai.role.${role.name}.test'),
              tooltip: l10n.aiRoleTest,
              onPressed: onTest,
              icon: const Icon(Icons.play_circle_outline),
            ),
          if (onUnbind != null)
            IconButton(
              key: Key('ai.role.${role.name}.unbind'),
              tooltip: l10n.aiRoleUnbind,
              onPressed: onUnbind,
              icon: const Icon(Icons.link_off),
            ),
        ],
      ),
    );
  }
}

enum _ConnectionAction { edit, budgets, discover, delete }

class _ConnectionRow extends StatelessWidget {
  const _ConnectionRow({
    required this.connection,
    required this.preset,
    required this.models,
    required this.onConfirm,
    required this.onAction,
  });

  final SfmAiConnection connection;
  final SfmAiPreset? preset;
  final int models;
  final VoidCallback onConfirm;
  final void Function(_ConnectionAction) onAction;

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final c = connection;
    final external = c.locality == SfmAiLocality.external;
    final error = c.healthError;
    return ListTile(
      key: Key('ai.connection.${c.id}'),
      leading: Icon(external ? Icons.cloud_outlined : Icons.lan_outlined),
      title: Text(c.name),
      subtitle: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Text('${preset?.name ?? c.presetId} · ${c.baseUrl}'),
          Wrap(
            spacing: SfmTokens.space2,
            runSpacing: SfmTokens.space1,
            children: [
              SfmStatusBadge(
                label: external ? l10n.aiConnectionExternal : l10n.aiConnectionLocal,
                tone: external ? SfmTone.warning : SfmTone.success,
              ),
              Text(l10n.aiConnectionModels(models)),
              if (c.health == SfmAiHealth.down)
                SfmStatusBadge(label: l10n.aiConnectionDown(error ?? ''), tone: SfmTone.danger),
            ],
          ),
          if (external && !c.externalConfirmed)
            Row(
              children: [
                Expanded(child: Text(l10n.aiConnectionNeedsConfirmation)),
                TextButton(onPressed: onConfirm, child: Text(l10n.aiConnectionConfirm)),
              ],
            ),
        ],
      ),
      trailing: PopupMenuButton<_ConnectionAction>(
        key: Key('ai.connection.${c.id}.menu'),
        onSelected: onAction,
        itemBuilder: (context) => [
          PopupMenuItem(value: _ConnectionAction.edit, child: Text(l10n.aiConnectionEdit)),
          PopupMenuItem(value: _ConnectionAction.budgets, child: Text(l10n.aiConnectionBudgets)),
          PopupMenuItem(value: _ConnectionAction.discover, child: Text(l10n.aiConnectionDiscover)),
          PopupMenuItem(value: _ConnectionAction.delete, child: Text(l10n.aiConnectionDelete)),
        ],
      ),
    );
  }
}

class _ModelRow extends StatelessWidget {
  const _ModelRow({
    required this.model,
    required this.onTest,
    required this.onRegister,
    required this.onDelete,
  });

  final SfmAiModel model;
  final Future<void> Function() onTest;
  final VoidCallback onRegister;
  final VoidCallback onDelete;

  String _source(SfmLocalizations l10n, String? source) => switch (source) {
    'catalog' => l10n.aiSourceCatalog,
    'discovery' => l10n.aiSourceDiscovery,
    'probe' => l10n.aiSourceProbe,
    'manual' => l10n.aiSourceManual,
    _ => source ?? '',
  };

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final locale = Localizations.localeOf(context).toLanguageTag();
    final m = model;
    final error = m.failingError;
    return Column(
      key: Key('ai.model.${m.id}'),
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        ListTile(
          title: Text(m.name),
          subtitle: Wrap(
            spacing: SfmTokens.space2,
            runSpacing: SfmTokens.space1,
            children: [
              Text(
                [
                  for (final role in SfmAiRole.values)
                    if (m.roles.contains(role)) role.name,
                ].join(', '),
              ),
              if (m.family.isNotEmpty) Text(m.family),
              if (m.missing) SfmStatusBadge(label: l10n.aiModelMissing, tone: SfmTone.warning),
              if (m.failing)
                SfmStatusBadge(label: l10n.aiModelFailing(error ?? ''), tone: SfmTone.danger),
              for (final MapEntry(key: role, value: probe) in m.probes.entries)
                probeBadge(l10n, probe, locale, role: role),
            ],
          ),
          trailing: PopupMenuButton<int>(
            key: Key('ai.model.${m.id}.menu'),
            onSelected: (choice) => switch (choice) {
              0 => unawaited(onTest()),
              1 => onRegister(),
              _ => onDelete(),
            },
            itemBuilder: (context) => [
              PopupMenuItem(value: 0, child: Text(l10n.aiRoleTest)),
              PopupMenuItem(value: 1, child: Text(l10n.aiModelRegister)),
              PopupMenuItem(value: 2, child: Text(l10n.aiConnectionDelete)),
            ],
          ),
        ),
        if (m.profile.isNotEmpty)
          ExpansionTile(
            title: Text(l10n.aiModelProfile),
            children: [
              for (final value in m.profile)
                ListTile(
                  dense: true,
                  title: Text(value.path),
                  subtitle: Text(
                    l10n.aiProfileSource('${value.value}', _source(l10n, value.source)),
                  ),
                ),
            ],
          ),
      ],
    );
  }
}
