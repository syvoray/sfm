// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import '../api.dart';
import '../errors.dart';
import '../generated/generated.dart';

/// The state of the AI (any signed-in user) and its administration (admins): connections,
/// models, the bindings of the roles, usage and the query understanding setting.
class AiEndpoints {
  AiEndpoints(this._api);

  final SfmApi _api;

  AiApi get _ai => AiApi(_api.authed);
  InsightsApi get _insights => InsightsApi(_api.authed);
  TaxonomyApi get _taxonomy => TaxonomyApi(_api.authed);

  /// GET /v1/ai/status (any signed-in user).
  Future<ApiAiStatus> status() => _api.call(() => _ai.getAiStatus());

  // /v1/admin/ai/* (admins). Lists come back as the list inside the response.

  Future<List<ApiAiPreset>> presets() async => (await _api.call(() => _ai.listAiPresets())).items;

  Future<List<ApiAiConnection>> connections() async =>
      (await _api.call(() => _ai.listAiConnections())).items;

  Future<ApiAiConnection> createConnection(ApiAiConnectionCreate body) =>
      _api.call(() => _ai.createAiConnection(apiAiConnectionCreate: body));

  Future<ApiAiConnection> updateConnection(String id, ApiAiConnectionUpdate body) =>
      _api.call(() => _ai.updateAiConnection(connectionId: id, apiAiConnectionUpdate: body));

  Future<void> deleteConnection(String id) =>
      _api.call(() => _ai.deleteAiConnection(connectionId: id));

  Future<List<ApiAiDiscoveredModel>> discover(String connectionId) async =>
      (await _api.call(() => _ai.discoverAiModels(connectionId: connectionId))).items;

  Future<List<ApiAiModel>> models({String? connectionId}) async =>
      (await _api.call(() => _ai.listAiModels(connectionId: connectionId))).items;

  Future<ApiAiModel> createModel(ApiAiModelCreate body) =>
      _api.call(() => _ai.createAiModel(apiAiModelCreate: body));

  Future<ApiAiModel> updateModel(String id, ApiAiModelUpdate body) =>
      _api.call(() => _ai.updateAiModel(modelId: id, apiAiModelUpdate: body));

  Future<void> deleteModel(String id) => _api.call(() => _ai.deleteAiModel(modelId: id));

  Future<ApiAiProbe> probe(String modelId, ApiAiRole role) => _api.call(
    () => _ai.probeAiModel(
      modelId: modelId,
      apiAiProbeRequest: ApiAiProbeRequest(role: role),
    ),
  );

  Future<List<ApiAiRoleBinding>> roles() async => (await _api.call(() => _ai.listAiRoles())).items;

  Future<ApiAiRolePreview> preview(ApiAiRole role, String modelId) => _api.call(
    () => _ai.previewAiRole(
      role: role,
      apiAiRolePreviewRequest: ApiAiRolePreviewRequest(modelId: modelId),
    ),
  );

  Future<ApiAiRoleBinding> bind(ApiAiRole role, ApiAiRoleBindingUpdate body) =>
      _api.call(() => _ai.bindAiRole(role: role, apiAiRoleBindingUpdate: body));

  Future<void> unbind(ApiAiRole role) => _api.call(() => _ai.unbindAiRole(role: role));

  /// GET /v1/admin/ai/usage with from and to as YYYY-MM-DD (UTC dates); the generated method would
  /// send DateTime.toString().
  Future<ApiAiUsageReport> usage({DateTime? from, DateTime? to}) async {
    final json = await _api.call(
      () => _api.authed.get<Map<String, Object?>>(
        '/v1/admin/ai/usage',
        queryParameters: {'from': ?_date(from), 'to': ?_date(to)},
      ),
    );
    return ApiAiUsageReport.fromJson(json);
  }

  Future<ApiAiSettings> settings() => _api.call(() => _ai.getAiSettings());

  // The files' insights and the taxonomy (P05).

  Future<ApiTaxonomy> taxonomy() => _api.call(() => _taxonomy.getTaxonomy());

  /// Admins.
  Future<ApiTaxonomy> replaceTaxonomy(ApiTaxonomy body) =>
      _api.call(() => _taxonomy.replaceTaxonomy(apiTaxonomy: body));

  /// Null while the file has no extracted text (404 text_not_available).
  Future<ApiExtractedText?> fileText(String fileId) =>
      _orNull('text_not_available', () => _api.call(() => _insights.getFileText(id: fileId)));

  /// Null while the file has no transcript (404 transcript_not_available).
  Future<ApiTranscript?> transcript(String fileId) => _orNull(
    'transcript_not_available',
    () => _api.call(() => _insights.getFileTranscript(id: fileId)),
  );

  /// POST /v1/files/{id}/reanalyze; scope "all" with everything, "analysis" otherwise.
  Future<void> reanalyze(String fileId, {bool everything = false}) => _api.call(
    () => _insights.reanalyzeFile(
      id: fileId,
      apiFileReanalyzeRequest: ApiFileReanalyzeRequest(
        scope: everything
            ? ApiFileReanalyzeRequestScopeEnum.ReanalyzeScopeAll
            : ApiFileReanalyzeRequestScopeEnum.ReanalyzeScopeAnalysis,
      ),
    ),
  );

  /// POST /v1/admin/reanalyze (admins; contract §4.14): with dryRun the estimate (200, nothing
  /// queued); with dryRun false the same estimate plus queued (202). dry_run always goes in the
  /// body, although the server takes its absence as true. The apps always fetch the estimate and
  /// ask before sending dryRun false.
  Future<ApiReanalyzeEstimate> reanalyzeFiles({
    String? spaceId,
    String? category,
    required bool dryRun,
  }) => _api.call(
    () => _insights.reanalyzeFiles(
      apiReanalyzeRequest: ApiReanalyzeRequest(
        spaceId: spaceId,
        category: category,
        dryRun: dryRun,
      ),
    ),
  );

  Future<ApiAnalysis> correctAnalysis(String fileId, ApiAnalysisPatch patch) =>
      _api.call(() => _insights.updateFileAnalysis(id: fileId, apiAnalysisPatch: patch));

  /// What [call] answers; null for a 404 with [code] (what the file does not have yet).
  Future<T?> _orNull<T>(String code, Future<T> Function() call) async {
    try {
      return await call();
    } on SfmApiException catch (e) {
      if (e.kind == SfmErrorKind.notFound && e.code == code) {
        return null;
      }
      rethrow;
    }
  }

  Future<ApiAiSettings> updateSettings(ApiAiSettingsUpdateQueryUnderstandingEnum mode) => _api.call(
    () => _ai.updateAiSettings(apiAiSettingsUpdate: ApiAiSettingsUpdate(queryUnderstanding: mode)),
  );
}

/// The UTC date of [time] as YYYY-MM-DD; null stays null.
String? _date(DateTime? time) {
  if (time == null) {
    return null;
  }
  final utc = time.toUtc();
  String two(int n) => n.toString().padLeft(2, '0');
  return '${utc.year.toString().padLeft(4, '0')}-${two(utc.month)}-${two(utc.day)}';
}
