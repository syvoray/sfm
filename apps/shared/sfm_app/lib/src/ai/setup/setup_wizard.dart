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
import '../../widgets/system_back.dart';
import '../admin/ai_admin_screen.dart';
import '../admin/bind_flow.dart';
import '../admin/confirm_dialogs.dart';
import '../admin/connection_dialogs.dart';
import '../labels.dart';
import 'recipes.dart';

final _presetsProvider = FutureProvider.autoDispose<List<SfmAiPreset>>(
  (ref) => ref.watch(aiAdminRepositoryProvider).presets(),
);
final _settingsProvider = FutureProvider.autoDispose<SfmAiSettings>(
  (ref) => ref.watch(aiAdminRepositoryProvider).settings(),
);

/// The model name the wizard offers for a runtime that does not list its models (P04's
/// recipes).
const _typedDefaults = {'whispercpp': 'ggml-large-v3-turbo'};

/// One connection of the chosen recipe, as it is being made.
class _Slot {
  _Slot({required this.roles, required this.port, required this.presets})
    : preset = presets.firstOrNull {
    url.text = preset == null ? '' : slotBaseUrl(preset!.defaultBaseUrl, port);
  }

  final Set<SfmAiRole> roles;
  final int? port;
  final List<SfmAiPreset> presets; // those of the recipe the server lists
  SfmAiPreset? preset;
  final url = TextEditingController();
  final key = TextEditingController();
  SfmAiConnection? connection;
  bool confirmed = false;
  bool skipped = false;
  bool busy = false;
  List<SfmAiDiscoveredModel> discovered = const [];
  bool typed = false; // the provider does not list its models
  bool listed = false; // its models were listed, or it takes a typed name

  /// Made, confirmed when external, and its models listed: until then Connect stays, to try again
  /// (a runtime that was not up yet, an address or a key to correct).
  bool get connected => connection != null && confirmed && listed;
  bool get done => connected || skipped;

  void dispose() {
    url.dispose();
    key.dispose();
  }
}

sealed class _RoleState {
  const _RoleState();
}

final class _Testing extends _RoleState {
  const _Testing();
}

final class _Tested extends _RoleState {
  const _Tested(this.latency);
  final Duration? latency;
}

final class _Failed extends _RoleState {
  const _Failed(this.error);
  final Object error;
}

/// /admin/ai/setup: step 1 recipe, 2 connections, 3 roles and tests, 4 review ("Step n of 4").
/// Nothing is written to the server before a connection is made (slot connect) or the roles are
/// bound (wizard.bind): leaving midway leaves only what was made, which /admin/ai shows.
class AiSetupWizard extends ConsumerStatefulWidget {
  const AiSetupWizard({super.key});

  @override
  ConsumerState<AiSetupWizard> createState() => _AiSetupWizardState();
}

class _AiSetupWizardState extends ConsumerState<AiSetupWizard> {
  int _step = 1;
  AiRecipe? _recipe;
  final List<_Slot> _slots = [];
  final Map<SfmAiRole, String> _choice = {};
  final Map<SfmAiRole, TextEditingController> _typed = {};
  final Map<SfmAiRole, _RoleState> _states = {};
  bool _binding = false;

  AiAdminRepository get _repo => ref.read(aiAdminRepositoryProvider);

  @override
  void dispose() {
    for (final slot in _slots) {
      slot.dispose();
    }
    for (final controller in _typed.values) {
      controller.dispose();
    }
    super.dispose();
  }

  void _say(String message) => ScaffoldMessenger.of(context)
    ..hideCurrentSnackBar()
    ..showSnackBar(SnackBar(content: Text(message)));

  static bool _available(AiRecipe recipe, List<SfmAiPreset> presets) =>
      recipe.slots.every((slot) => slot.presets.any((id) => presets.any((p) => p.id == id)));

  void _start(AiRecipe recipe, List<SfmAiPreset> presets) {
    for (final slot in _slots) {
      slot.dispose();
    }
    _slots
      ..clear()
      ..addAll([
        for (final slot in recipe.slots)
          _Slot(
            roles: slot.roles,
            port: slot.port,
            presets: [for (final id in slot.presets) ...presets.where((p) => p.id == id)],
          ),
      ]);
  }

  /// The slot serving [role]: the first connected one that lists it.
  _Slot? _slotOf(SfmAiRole role) =>
      _slots.where((s) => s.connected && s.roles.contains(role)).firstOrNull;

  List<SfmAiRole> get _roles => [
    for (final role in SfmAiRole.values)
      if (_slotOf(role) != null) role,
  ];

  void _toRoles() {
    final hints = _recipe?.modelHints ?? const {};
    for (final role in _roles) {
      final slot = _slotOf(role)!;
      if (slot.typed) {
        _typed.putIfAbsent(
          role,
          () => TextEditingController(text: _typedDefaults[slot.preset?.id] ?? ''),
        );
      } else {
        final picked = pickModel(role, slot.discovered, hints[role] ?? const []);
        if (picked != null) {
          _choice.putIfAbsent(role, () => picked);
        }
      }
    }
  }

  String? _chosen(SfmAiRole role) {
    final typed = _typed[role]?.text.trim();
    return _slotOf(role)?.typed ?? false ? (typed?.isEmpty ?? true ? null : typed) : _choice[role];
  }

  Future<void> _connect(_Slot slot) async {
    final preset = slot.preset;
    if (preset == null) {
      return;
    }
    final l10n = SfmLocalizations.of(context);
    setState(() => slot.busy = true);
    try {
      final key = slot.key.text.trim();
      final url = slot.url.text.trim();
      final made = slot.connection;
      if (made == null) {
        slot.connection = await _connectionFor(slot, preset, url, key);
      } else if (made.baseUrl != url || key.isNotEmpty) {
        // Tried again with another address or key; another address is confirmed again.
        slot
          ..connection = await _repo.updateConnection(
            made.id,
            SfmAiConnectionInput(
              baseUrl: made.baseUrl == url ? null : url,
              apiKey: key.isEmpty ? null : key,
            ),
          )
          ..confirmed = slot.confirmed && made.baseUrl == url;
      }
      if (!mounted) {
        return;
      }
      slot.confirmed =
          slot.confirmed ||
          await confirmConnectionIfExternal(context, _repo, slot.connection!, preset);
      if (slot.confirmed) {
        await _discover(slot);
      }
    } on Exception catch (e) {
      if (mounted) {
        _say(aiAdminErrorText(l10n, e));
      }
    } finally {
      ref
        ..invalidate(aiConnectionsProvider)
        ..invalidate(aiModelsProvider);
      if (mounted) {
        setState(() => slot.busy = false);
      }
    }
  }

  Future<void> _discover(_Slot slot) async {
    try {
      slot.discovered = await _repo.discover(slot.connection!.id);
    } on SfmApiException catch (e) {
      if (e.code != 'discovery_unsupported') {
        rethrow;
      }
      slot.typed = true;
    }
    slot.listed = true;
  }

  /// The connection of [slot]: the one the server already has with the same preset and address
  /// (the assistant run again), or a new one named after the preset and its roles, numbered when
  /// that name is taken.
  Future<SfmAiConnection> _connectionFor(
    _Slot slot,
    SfmAiPreset preset,
    String url,
    String key,
  ) async {
    final existing = await _repo.connections();
    final same = existing
        .where((c) => c.presetId == preset.id && _sameUrl(c.baseUrl, url))
        .firstOrNull;
    if (same != null) {
      return key.isEmpty
          ? same
          : _repo.updateConnection(same.id, SfmAiConnectionInput(apiKey: key));
    }
    final base =
        '${preset.name} · ${[for (final role in SfmAiRole.values)
          if (slot.roles.contains(role)) role.name].join('+')}';
    final taken = {for (final c in existing) c.name.toLowerCase()};
    var name = base;
    for (var n = 2; taken.contains(name.toLowerCase()); n++) {
      name = '$base ($n)';
    }
    return _repo.createConnection(
      SfmAiConnectionInput(
        name: name,
        presetId: preset.id,
        baseUrl: url,
        apiKey: key.isEmpty ? null : key,
      ),
    );
  }

  static bool _sameUrl(String a, String b) {
    String bare(String url) => url.trim().replaceFirst(RegExp(r'/+$'), '');
    return bare(a) == bare(b);
  }

  Future<void> _addCustom(List<SfmAiPreset> presets) async {
    final l10n = SfmLocalizations.of(context);
    final input = await showConnectionDialog(context, presets: presets);
    if (input == null || !mounted) {
      return;
    }
    try {
      final created = await _repo.createConnection(input);
      final preset = presets.firstWhere((p) => p.id == created.presetId);
      final slot = _Slot(roles: preset.roles.keys.toSet(), port: null, presets: [preset])
        ..connection = created;
      setState(() => _slots.add(slot));
      if (!mounted) {
        return;
      }
      slot.confirmed = await confirmConnectionIfExternal(context, _repo, created, preset);
      if (slot.confirmed) {
        await _discover(slot);
      }
    } on Exception catch (e) {
      if (mounted) {
        _say(aiAdminErrorText(l10n, e));
      }
    } finally {
      if (mounted) {
        setState(() {});
      }
    }
  }

  /// Registers [name] on the slot's connection for [roles] (adding them to a model already
  /// registered there); its id.
  Future<String> _register(_Slot slot, String name, Set<SfmAiRole> roles) async {
    final id = slot.connection!.id;
    final existing = (await _repo.models(connectionId: id)).where((m) => m.name == name);
    final model = existing.firstOrNull;
    if (model == null) {
      return (await _repo.registerModel(connectionId: id, name: name, roles: roles)).id;
    }
    if (!model.roles.containsAll(roles)) {
      await _repo.setModelRoles(model.id, {...model.roles, ...roles});
    }
    return model.id;
  }

  Future<void> _bindAll() async {
    final l10n = SfmLocalizations.of(context);
    setState(() => _binding = true);
    final ids = <SfmAiRole, String>{};
    try {
      // Each chosen name once per connection, with the roles that chose it.
      for (final slot in _slots.where((s) => s.connected)) {
        final byName = <String, Set<SfmAiRole>>{};
        for (final role in _roles) {
          final name = _chosen(role);
          if (name != null && _slotOf(role) == slot) {
            byName.putIfAbsent(name, () => {}).add(role);
          }
        }
        for (final MapEntry(key: name, value: roles) in byName.entries) {
          final id = await _register(slot, name, roles);
          for (final role in roles) {
            ids[role] = id;
          }
        }
      }
      for (final role in _roles) {
        final id = ids[role];
        if (id != null && mounted) {
          await _bindOne(role, id);
        }
      }
    } on Exception catch (e) {
      if (mounted) {
        _say(aiAdminErrorText(l10n, e));
      }
    } finally {
      if (mounted) {
        setState(() => _binding = false);
      }
    }
  }

  Future<void> _retry(SfmAiRole role) async {
    final slot = _slotOf(role);
    final name = _chosen(role);
    if (slot == null || name == null) {
      return;
    }
    try {
      await _bindOne(role, await _register(slot, name, {role}));
    } on Exception catch (e) {
      if (mounted) {
        setState(() => _states[role] = _Failed(e));
      }
    }
  }

  /// Binds [role] and shows how its test went: the latency of the model's latest test of it.
  Future<void> _bindOne(SfmAiRole role, String modelId) async {
    setState(() => _states[role] = const _Testing());
    try {
      final bound = await bindRole(context, _repo, role, modelId);
      if (bound == null) {
        if (mounted) {
          setState(() => _states.remove(role));
        }
        return;
      }
      final slot = _slotOf(role)!;
      final models = await _repo.models(connectionId: slot.connection!.id);
      final probe = models.where((m) => m.id == modelId).firstOrNull?.probes[role];
      if (mounted) {
        setState(() => _states[role] = _Tested(probe?.latency));
      }
    } on Exception catch (e) {
      if (mounted) {
        setState(() => _states[role] = _Failed(e));
      }
    } finally {
      ref
        ..invalidate(aiStatusProvider)
        ..invalidate(aiModelsProvider)
        ..invalidate(aiConnectionsProvider);
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final theme = Theme.of(context);
    final presets = ref.watch(_presetsProvider).value ?? const <SfmAiPreset>[];
    final recipe = _recipe;
    final none = recipe?.id == 'none' && _step > 1;
    final Widget body = switch (_step) {
      _ when none => _NonePage(),
      1 => _recipes(context, presets),
      2 => _connections(context, presets),
      3 => _rolesStep(context),
      _ => const _Review(),
    };
    final canGo = switch (_step) {
      1 => recipe != null && _available(recipe, presets),
      2 => _slots.every((s) => s.done) && (recipe?.id != 'custom' || _slots.isNotEmpty),
      3 => !_binding,
      _ => false,
    };
    final finish = none || _step == 4;
    return SystemBack(
      onBack: () => context.go('/admin/ai'),
      child: Scaffold(
        appBar: AppBar(title: Text(l10n.aiSetupTitle)),
        body: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(
                SfmTokens.space4,
                SfmTokens.space3,
                SfmTokens.space4,
                0,
              ),
              child: Text(l10n.wizardStep(_step), style: theme.textTheme.labelLarge),
            ),
            Expanded(child: body),
            const Divider(height: 1),
            Padding(
              padding: const EdgeInsets.all(SfmTokens.space3),
              child: Row(
                children: [
                  if (_step > 1)
                    TextButton(
                      key: const Key('wizard.back'),
                      onPressed: () => setState(() => _step--),
                      child: Text(l10n.wizardBack),
                    ),
                  const Spacer(),
                  if (finish)
                    FilledButton(
                      key: const Key('wizard.finish'),
                      onPressed: () => context.go('/admin/ai'),
                      child: Text(l10n.wizardFinish),
                    )
                  else
                    FilledButton(
                      key: const Key('wizard.next'),
                      onPressed: canGo
                          ? () => setState(() {
                              if (_step == 1 && recipe != null) {
                                _start(recipe, presets);
                              }
                              if (_step == 2) {
                                _toRoles();
                              }
                              _step++;
                            })
                          : null,
                      child: Text(l10n.wizardNext),
                    ),
                ],
              ),
            ),
          ],
        ),
      ),
    );
  }

  Widget _recipes(BuildContext context, List<SfmAiPreset> presets) {
    final l10n = SfmLocalizations.of(context);
    final theme = Theme.of(context);
    String title(String id) => switch (id) {
      'reference' => l10n.recipeReferenceTitle,
      'single_machine' => l10n.recipeSingleTitle,
      'cloud_only' => l10n.recipeCloudTitle,
      'hybrid' => l10n.recipeHybridTitle,
      'none' => l10n.recipeNoneTitle,
      _ => l10n.recipeCustomTitle,
    };
    String body(String id) => switch (id) {
      'reference' => l10n.recipeReferenceBody,
      'single_machine' => l10n.recipeSingleBody,
      'cloud_only' => l10n.recipeCloudBody,
      'hybrid' => l10n.recipeHybridBody,
      'none' => l10n.recipeNoneBody,
      _ => l10n.recipeCustomBody,
    };
    return ListView(
      padding: const EdgeInsets.all(SfmTokens.space4),
      children: [
        Text(l10n.wizardRecipeTitle, style: theme.textTheme.titleLarge),
        const SizedBox(height: SfmTokens.space3),
        for (final recipe in aiRecipes)
          Builder(
            builder: (context) {
              final available = _available(recipe, presets);
              final selected = _recipe?.id == recipe.id;
              return Card(
                key: Key('wizard.recipe.${recipe.id}'),
                color: selected ? theme.colorScheme.secondaryContainer : null,
                child: ListTile(
                  enabled: available,
                  selected: selected,
                  title: Text(title(recipe.id)),
                  subtitle: Text(available ? body(recipe.id) : l10n.recipeUnavailable),
                  onTap: () => setState(() => _recipe = recipe),
                ),
              );
            },
          ),
      ],
    );
  }

  Widget _connections(BuildContext context, List<SfmAiPreset> presets) {
    final l10n = SfmLocalizations.of(context);
    return ListView(
      padding: const EdgeInsets.all(SfmTokens.space4),
      children: [
        for (final (n, slot) in _slots.indexed)
          Card(
            key: Key('wizard.slot.$n'),
            child: Padding(
              padding: const EdgeInsets.all(SfmTokens.space4),
              child: Column(
                crossAxisAlignment: CrossAxisAlignment.stretch,
                spacing: SfmTokens.space3,
                children: [
                  Text(
                    l10n.wizardSlotServes(
                      [
                        for (final role in SfmAiRole.values)
                          if (slot.roles.contains(role)) roleTitle(l10n, role),
                      ].join(', '),
                    ),
                  ),
                  DropdownMenu<SfmAiPreset>(
                    key: Key('wizard.slot.$n.preset'),
                    expandedInsets: EdgeInsets.zero,
                    enabled: slot.connection == null,
                    initialSelection: slot.preset,
                    label: Text(l10n.aiConnectionPreset),
                    dropdownMenuEntries: [
                      for (final p in slot.presets) DropdownMenuEntry(value: p, label: p.name),
                    ],
                    onSelected: (p) => setState(() {
                      slot.preset = p;
                      if (p != null) {
                        slot.url.text = slotBaseUrl(p.defaultBaseUrl, slot.port);
                      }
                    }),
                  ),
                  TextField(
                    key: Key('wizard.slot.$n.url'),
                    controller: slot.url,
                    enabled: !slot.connected,
                    decoration: InputDecoration(labelText: l10n.aiConnectionUrl),
                  ),
                  if (slot.preset?.needsKey ?? false)
                    TextField(
                      key: Key('wizard.slot.$n.key'),
                      controller: slot.key,
                      obscureText: true,
                      enabled: !slot.connected,
                      decoration: InputDecoration(labelText: l10n.aiConnectionKey),
                    ),
                  Row(
                    children: [
                      if (slot.connected)
                        SfmStatusBadge(
                          label: l10n.wizardConnected,
                          tone: SfmTone.success,
                          icon: Icons.check,
                        )
                      else ...[
                        FilledButton(
                          key: Key('wizard.slot.$n.connect'),
                          onPressed: slot.busy || slot.skipped
                              ? null
                              : () => unawaited(_connect(slot)),
                          child: Text(l10n.wizardConnect),
                        ),
                        const SizedBox(width: SfmTokens.space2),
                        TextButton(
                          key: Key('wizard.slot.$n.skip'),
                          onPressed: slot.busy
                              ? null
                              : () => setState(() => slot.skipped = !slot.skipped),
                          child: Text(l10n.wizardSkip),
                        ),
                      ],
                    ],
                  ),
                ],
              ),
            ),
          ),
        if (_recipe?.id == 'custom')
          Align(
            alignment: AlignmentDirectional.centerStart,
            child: TextButton.icon(
              key: const Key('wizard.add'),
              onPressed: () => unawaited(_addCustom(presets)),
              icon: const Icon(Icons.add_link),
              label: Text(l10n.aiConnectionAdd),
            ),
          ),
      ],
    );
  }

  Widget _rolesStep(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final theme = Theme.of(context);
    final locale = Localizations.localeOf(context).toLanguageTag();
    final connected = _slots.where((s) => s.connected).toList();
    return ListView(
      padding: const EdgeInsets.all(SfmTokens.space4),
      children: [
        for (final slot in connected)
          if (slot.connection!.locality == SfmAiLocality.external)
            ListTile(
              leading: const Icon(Icons.cloud_outlined),
              title: Text(slot.connection!.name),
              subtitle: Text(
                '${l10n.aiConnectionExternal} · ${l10n.aiConnectionModels(slot.discovered.length)}',
              ),
            )
          else
            ListTile(
              leading: const Icon(Icons.lan_outlined),
              title: Text(slot.connection!.name),
              subtitle: Text(
                '${l10n.aiConnectionLocal} · ${l10n.aiConnectionModels(slot.discovered.length)}',
              ),
            ),
        const Divider(),
        for (final role in _roles)
          Padding(
            key: Key('wizard.role.${role.name}'),
            padding: const EdgeInsets.symmetric(vertical: SfmTokens.space2),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.stretch,
              spacing: SfmTokens.space1,
              children: [
                Text('${role.name} · ${roleTitle(l10n, role)}', style: theme.textTheme.titleSmall),
                if (_slotOf(role)!.typed)
                  TextField(
                    controller: _typed[role],
                    decoration: InputDecoration(labelText: l10n.wizardTypeModel),
                  )
                else
                  DropdownMenu<String>(
                    expandedInsets: EdgeInsets.zero,
                    initialSelection: _choice[role],
                    hintText: l10n.wizardModelHint,
                    dropdownMenuEntries: [
                      for (final m in _slotOf(role)!.discovered)
                        DropdownMenuEntry(value: m.name, label: m.name),
                    ],
                    onSelected: (name) => setState(() {
                      if (name != null) {
                        _choice[role] = name;
                      }
                    }),
                  ),
                Row(
                  children: [
                    Expanded(
                      child: KeyedSubtree(
                        key: Key('wizard.role.${role.name}.state'),
                        child: Align(
                          alignment: AlignmentDirectional.centerStart,
                          child: switch (_states[role]) {
                            _Testing() => Text(l10n.wizardTesting),
                            _Tested(:final latency?) => SfmStatusBadge(
                              label: l10n.aiRoleTested(formatSeconds(latency, locale)),
                              tone: SfmTone.success,
                              icon: Icons.check,
                            ),
                            _Tested() => SfmStatusBadge(
                              label: l10n.aiStatusAvailable,
                              tone: SfmTone.success,
                              icon: Icons.check,
                            ),
                            _Failed(:final error) => Text(aiAdminErrorText(l10n, error)),
                            null => const Text(''),
                          },
                        ),
                      ),
                    ),
                    if (_states[role] is _Failed)
                      TextButton(
                        key: Key('wizard.role.${role.name}.retry'),
                        onPressed: _binding ? null : () => unawaited(_retry(role)),
                        child: Text(l10n.actionRetry),
                      ),
                  ],
                ),
              ],
            ),
          ),
        const SizedBox(height: SfmTokens.space3),
        Align(
          alignment: AlignmentDirectional.centerStart,
          child: FilledButton.icon(
            key: const Key('wizard.bind'),
            onPressed: _binding ? null : () => unawaited(_bindAll()),
            icon: const Icon(Icons.play_arrow),
            label: Text(l10n.wizardBind),
          ),
        ),
      ],
    );
  }
}

class _NonePage extends StatelessWidget {
  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    return Padding(
      padding: const EdgeInsets.all(SfmTokens.space6),
      child: SfmEmptyState(
        icon: Icons.folder_outlined,
        title: l10n.recipeNoneTitle,
        message: l10n.recipeNoneBody,
      ),
    );
  }
}

/// Step 4: the five roles (technical name, model · connection, state) and the understanding of
/// searches.
class _Review extends ConsumerWidget {
  const _Review();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = SfmLocalizations.of(context);
    final theme = Theme.of(context);
    final status = ref.watch(aiStatusProvider).value;
    final settings = ref.watch(_settingsProvider).value;
    return ListView(
      padding: const EdgeInsets.all(SfmTokens.space4),
      children: [
        Text(l10n.wizardReviewTitle, style: theme.textTheme.titleLarge),
        for (final role in SfmAiRole.values)
          if (status?.role(role) case final r?)
            ListTile(
              key: Key('wizard.review.${role.name}'),
              title: Text(role.name),
              subtitle: Text(
                r.bound ? l10n.aiStatusProviderModel(r.provider, r.model) : l10n.aiRoleUnbound,
              ),
              trailing: Text(
                r.available ? l10n.aiStatusAvailable : roleReasonText(l10n, r.reason ?? ''),
              ),
            ),
        const SizedBox(height: SfmTokens.space4),
        Text(l10n.aiQueryTitle, style: theme.textTheme.titleMedium),
        if (settings != null)
          Align(
            alignment: AlignmentDirectional.centerStart,
            child: SegmentedButton<SfmQueryUnderstanding>(
              key: const Key('wizard.qu'),
              segments: [
                ButtonSegment(value: SfmQueryUnderstanding.auto, label: Text(l10n.aiQueryAuto)),
                ButtonSegment(value: SfmQueryUnderstanding.on, label: Text(l10n.aiQueryOn)),
                ButtonSegment(value: SfmQueryUnderstanding.off, label: Text(l10n.aiQueryOff)),
              ],
              selected: {settings.queryUnderstanding},
              onSelectionChanged: (choice) async {
                final messenger = ScaffoldMessenger.of(context);
                try {
                  await ref.read(aiAdminRepositoryProvider).setQueryUnderstanding(choice.single);
                } on Exception catch (e) {
                  messenger.showSnackBar(SnackBar(content: Text(aiAdminErrorText(l10n, e))));
                }
                if (context.mounted) {
                  ref.invalidate(_settingsProvider);
                }
              },
            ),
          ),
        if (settings != null) ...[
          Text(settings.effective ? l10n.aiQueryNowOn : l10n.aiQueryNowOff),
          Text(
            l10n.aiQueryExplain,
            style: theme.textTheme.bodySmall?.copyWith(color: theme.colorScheme.onSurfaceVariant),
          ),
          if (settings.effective && status?.role(SfmAiRole.chat).locality == SfmAiLocality.external)
            SfmBanner(
              message: l10n.aiQueryExternalWarning,
              tone: SfmTone.warning,
              icon: Icons.cloud_outlined,
            ),
        ],
      ],
    );
  }
}
