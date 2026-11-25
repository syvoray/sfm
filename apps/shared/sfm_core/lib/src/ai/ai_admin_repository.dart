// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:sfm_api/sfm_api.dart';

import '../ai_mapping.dart';
import '../ai_models.dart';

/// The administration of the AI (admins), the index and the queue, in the app's types.
class AiAdminRepository {
  AiAdminRepository({required this._api});

  final SfmApi _api;

  Future<List<SfmAiPreset>> presets() async => [
    for (final p in await _api.ai.presets()) presetFromApi(p),
  ];

  Future<List<SfmAiConnection>> connections() async => [
    for (final c in await _api.ai.connections()) connectionFromApi(c),
  ];

  Future<SfmAiConnection> createConnection(SfmAiConnectionInput input) async =>
      connectionFromApi(await _api.ai.createConnection(connectionCreateToApi(input)));

  Future<SfmAiConnection> updateConnection(String id, SfmAiConnectionInput input) async =>
      connectionFromApi(await _api.ai.updateConnection(id, connectionUpdateToApi(input)));

  Future<void> deleteConnection(String id) => _api.ai.deleteConnection(id);

  Future<List<SfmAiDiscoveredModel>> discover(String connectionId) async => [
    for (final m in await _api.ai.discover(connectionId)) discoveredModelFromApi(m),
  ];

  Future<List<SfmAiModel>> models({String? connectionId}) async => [
    for (final m in await _api.ai.models(connectionId: connectionId)) modelFromApi(m),
  ];

  Future<SfmAiModel> registerModel({
    required String connectionId,
    required String name,
    required Set<SfmAiRole> roles,
  }) async => modelFromApi(
    await _api.ai.createModel(
      ApiAiModelCreate(connectionId: connectionId, name: name, roles: _roles(roles)),
    ),
  );

  Future<SfmAiModel> setModelRoles(String modelId, Set<SfmAiRole> roles) async =>
      modelFromApi(await _api.ai.updateModel(modelId, ApiAiModelUpdate(roles: _roles(roles))));

  Future<void> deleteModel(String modelId) => _api.ai.deleteModel(modelId);

  Future<SfmAiProbe> probe(String modelId, SfmAiRole role) async =>
      probeFromApi(await _api.ai.probe(modelId, aiRoleToApi(role)));

  /// The roles this app knows, in their order.
  Future<List<SfmAiRoleBinding>> roles() async => [
    for (final b in await _api.ai.roles())
      if (aiRoleFromApi(b.role) != null) bindingFromApi(b),
  ]..sort((a, b) => a.role.index.compareTo(b.role.index));

  Future<SfmAiPreview> preview(SfmAiRole role, String modelId) async =>
      previewFromApi(await _api.ai.preview(aiRoleToApi(role), modelId));

  Future<SfmAiRoleBinding> bind(
    SfmAiRole role,
    String modelId, {
    int? concurrency,
    bool confirmExternal = false,
    bool confirmEstimate = false,
  }) async => bindingFromApi(
    await _api.ai.bind(
      aiRoleToApi(role),
      ApiAiRoleBindingUpdate(
        modelId: modelId,
        concurrency: concurrency,
        confirmExternal: confirmExternal ? true : null,
        confirmEstimate: confirmEstimate ? true : null,
      ),
    ),
  );

  Future<void> unbind(SfmAiRole role) => _api.ai.unbind(aiRoleToApi(role));

  Future<SfmAiUsageReport> usage({required DateTime from, required DateTime to}) async =>
      usageFromApi(await _api.ai.usage(from: from, to: to));

  Future<SfmAiSettings> settings() async => aiSettingsFromApi(await _api.ai.settings());

  Future<SfmAiSettings> setQueryUnderstanding(SfmQueryUnderstanding mode) async =>
      aiSettingsFromApi(await _api.ai.updateSettings(queryUnderstandingToApi(mode)));

  Future<SfmIndexStatus> indexStatus() async => indexStatusFromApi(await _api.search.indexStatus());

  /// quantization is scalar, binary or none (ArgumentError otherwise); null keeps the current one.
  Future<SfmIndexStatus> reindex({String? quantization}) async {
    final ApiReindexRequestQuantizationEnum? q;
    if (quantization == null) {
      q = null;
    } else {
      q = ApiReindexRequestQuantizationEnum.values
          .where((v) => v.toString() == quantization && quantization != 'unknown_default_open_api')
          .firstOrNull;
      if (q == null) {
        throw ArgumentError.value(quantization, 'quantization', 'scalar, binary or none');
      }
    }
    return indexStatusFromApi(await _api.search.reindex(quantization: q));
  }

  Future<SfmQueueStats> queueStats() async => queueStatsFromApi(await _api.admin.queueStats());

  static List<ApiAiRole> _roles(Set<SfmAiRole> roles) => [
    for (final r in SfmAiRole.values)
      if (roles.contains(r)) aiRoleToApi(r),
  ];
}
