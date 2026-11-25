// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// With mapping.dart, the only files of sfm_core that see generated types: the AI features' Api*
/// in, Sfm* out, and back for what the app sends. Generated enums are read by toString() (the
/// contract's value), never by the case's name; values a newer server added map to safe defaults.
library;

import 'package:sfm_api/models.dart';

import 'ai_models.dart';
import 'mapping.dart';
import 'models.dart';

/// The contract's value of a generated enum; the generator's catch-all reads as "unknown".
String _value(Object value) {
  final text = value.toString();
  return text == 'unknown_default_open_api' ? 'unknown' : text;
}

/// The app's enum value named as the contract's [value] (one word); otherwise when none is.
T _byValue<T extends Enum>(List<T> values, String value, T otherwise) =>
    values.asNameMap()[value] ?? otherwise;

/// Generated enum values by the contract's value; null for a value the generator does not have.
T? _generated<T extends Object>(List<T> values, String value) =>
    values.where((v) => v.toString() == value).firstOrNull;

DateTime _day(DateTime date) => DateTime.utc(date.year, date.month, date.day);

// --- AI status ---

/// Null for a role this app does not know.
SfmAiRole? aiRoleFromApi(ApiAiRole role) => SfmAiRole.values.asNameMap()[_value(role)];

ApiAiRole aiRoleToApi(SfmAiRole role) => _generated(ApiAiRole.values, role.name)!;

SfmAiRoleStatus? _roleStatusFromApi(ApiAiRoleStatus status) {
  final role = aiRoleFromApi(status.role);
  if (role == null) {
    return null;
  }
  return SfmAiRoleStatus(
    role: role,
    bound: status.bound,
    available: status.available,
    locality: switch (status.locality) {
      null => null,
      final l => SfmAiLocality.values.asNameMap()[_value(l)],
    },
    provider: status.provider,
    model: status.model,
    reason: status.reason == null ? null : _value(status.reason!),
  );
}

SfmAiStatus aiStatusFromApi(ApiAiStatus status) => SfmAiStatus(
  roles: [for (final r in status.roles) ?_roleStatusFromApi(r)]
    ..sort((a, b) => a.role.index.compareTo(b.role.index)),
  queryUnderstanding: status.queryUnderstanding,
);

/// The ai.status event: the shape of GET /v1/ai/status.
SfmAiStatus aiStatusFromEvent(Map<String, Object?> data) =>
    aiStatusFromApi(ApiAiStatus.fromJson(data));

/// The pipeline.progress event: version_id, status, stages (node_id is ignored).
SfmPipeline pipelineFromEvent(Map<String, Object?> data) =>
    pipelineFromApi(ApiPipelineStatus.fromJson(data));

// --- File insights and taxonomy ---

/// An unknown sensitivity maps to none.
SfmAnalysis analysisFromApi(ApiAnalysis analysis) => SfmAnalysis(
  versionId: analysis.versionId,
  title: analysis.title,
  summary: analysis.summary,
  category: analysis.category,
  docType: analysis.docType,
  language: analysis.language,
  entities: SfmEntities(
    people: analysis.entities.people,
    organizations: analysis.entities.organizations,
    places: analysis.entities.places,
    products: analysis.entities.products,
  ),
  keyDates: [for (final d in analysis.keyDates) SfmKeyDate(date: _day(d.date), label: d.label)],
  amounts: [
    for (final a in analysis.amounts)
      SfmAmount(value: a.value, currency: a.currency, label: a.label),
  ],
  sensitivity: _byValue(SfmSensitivity.values, _value(analysis.sensitivity), SfmSensitivity.none),
  suggestedName: analysis.suggestedName,
  confidence: analysis.confidence,
  model: analysis.model,
  userFields: {
    for (final f in analysis.userFields)
      if (_value(f) != 'unknown') _value(f),
  },
  updatedAt: analysis.updatedAt.toUtc(),
);

/// dismissSuggestedName sends suggested_name "".
ApiAnalysisPatch analysisCorrectionToApi(SfmAnalysisCorrection correction) => ApiAnalysisPatch(
  title: correction.title,
  summary: correction.summary,
  category: correction.category,
  docType: correction.docType,
  suggestedName: correction.dismissSuggestedName ? '' : null,
);

SfmExtractedText extractedTextFromApi(ApiExtractedText text) => SfmExtractedText(
  pages: [
    for (final p in text.pages)
      SfmExtractedPage(page: p.page, text: p.text, needsVision: p.needsVision),
  ],
  truncated: text.truncated,
);

SfmTranscript transcriptFromApi(ApiTranscript transcript) => SfmTranscript(
  language: transcript.language,
  segments: [
    for (final s in transcript.segments)
      SfmTranscriptSegment(
        start: Duration(milliseconds: s.startMs),
        end: Duration(milliseconds: s.endMs),
        text: s.text,
      ),
  ],
);

SfmTaxonomyCategory taxonomyCategoryFromApi(ApiTaxonomyCategory category) => SfmTaxonomyCategory(
  key: category.key,
  label: category.label,
  description: category.description,
);

ApiTaxonomy taxonomyToApi(List<SfmTaxonomyCategory> categories) => ApiTaxonomy(
  categories: [
    for (final c in categories)
      ApiTaxonomyCategory(key: c.key, label: c.label, description: c.description),
  ],
);

SfmReanalyzeEstimate reanalyzeEstimateFromApi(ApiReanalyzeEstimate estimate) =>
    SfmReanalyzeEstimate(
      files: estimate.files,
      calls: estimate.calls,
      inputTokens: estimate.inputTokens,
      external: estimate.external_,
      queued: estimate.queued,
    );

// --- Notes ---

/// audioUrl is audio_url resolved against baseUrl.
SfmNote noteFromApi(ApiNote note, Uri baseUrl) => SfmNote(
  id: note.id,
  nodeId: note.nodeId,
  authorId: note.authorId,
  kind: _value(note.kind) == 'voice' ? SfmNoteKind.voice : SfmNoteKind.text,
  text: note.text,
  transcriptStatus: switch (note.transcriptStatus) {
    null => null,
    final s => const {
      'pending': SfmTranscriptStatus.pending,
      'done': SfmTranscriptStatus.done,
      'failed': SfmTranscriptStatus.failed,
      'no_model': SfmTranscriptStatus.noModel,
    }[_value(s)],
  },
  duration: note.durationMs == null ? null : Duration(milliseconds: note.durationMs!),
  audioUrl: note.audioUrl == null ? null : baseUrl.resolve(note.audioUrl!),
  createdAt: note.createdAt.toUtc(),
  updatedAt: note.updatedAt.toUtc(),
);

// --- Search and Ask ---

SfmLocator locatorFromApi(ApiLocator locator) => SfmLocator(
  page: locator.page,
  start: locator.startMs == null ? null : Duration(milliseconds: locator.startMs!),
  end: locator.endMs == null ? null : Duration(milliseconds: locator.endMs!),
  noteId: locator.noteId,
);

const _dateFields = {
  'created_at': SfmDateField.createdAt,
  'updated_at': SfmDateField.updatedAt,
  'captured_at': SfmDateField.capturedAt,
};

/// Unknown media kinds are dropped.
SfmSearchFilters filtersFromApi(ApiSearchFilters filters) => SfmSearchFilters(
  folderId: filters.folderId,
  mediaKinds: [
    for (final k in filters.mediaKinds ?? const <ApiSearchFiltersMediaKindsEnum>[])
      ?SfmMediaKind.values.asNameMap()[_value(k)],
  ],
  categories: filters.categories ?? const [],
  tags: filters.tags ?? const [],
  mime: filters.mime ?? const [],
  language: filters.language,
  hasNotes: filters.hasNotes,
  date: switch (filters.date) {
    null => null,
    final d when _dateFields.containsKey(_value(d.field)) => SfmDateRange(
      field: _dateFields[_value(d.field)]!,
      from: d.from?.toUtc(),
      to: d.to?.toUtc(),
    ),
    _ => null,
  },
);

/// Empty lists and nulls are left out.
ApiSearchFilters filtersToApi(SfmSearchFilters filters) => ApiSearchFilters(
  folderId: filters.folderId,
  mediaKinds: filters.mediaKinds.isEmpty
      ? null
      : [
          for (final k in filters.mediaKinds)
            _generated(ApiSearchFiltersMediaKindsEnum.values, k.name)!,
        ],
  categories: filters.categories.isEmpty ? null : filters.categories,
  tags: filters.tags.isEmpty ? null : filters.tags,
  mime: filters.mime.isEmpty ? null : filters.mime,
  language: filters.language,
  hasNotes: filters.hasNotes,
  date: switch (filters.date) {
    null => null,
    final d => ApiSearchDateRange(
      field: _generated(
        ApiSearchDateRangeFieldEnum.values,
        _dateFields.entries.firstWhere((e) => e.value == d.field).key,
      )!,
      from: d.from?.toUtc(),
      to: d.to?.toUtc(),
    ),
  },
);

SfmDegraded degradedFromApi(ApiDegraded degraded) => SfmDegraded(
  const {
        'rerank_unavailable': SfmDegradedCode.rerankUnavailable,
        'embed_unavailable': SfmDegradedCode.embedUnavailable,
        'reindexing': SfmDegradedCode.reindexing,
        'dense_incomplete': SfmDegradedCode.denseIncomplete,
      }[_value(degraded.code)] ??
      SfmDegradedCode.unknown,
  coverage: degraded.coverage,
);

/// An unknown kind of passage reads as content.
SfmMatchKind _matchKind(Object kind) =>
    _byValue(SfmMatchKind.values, _value(kind), SfmMatchKind.content);

SfmSearchResult searchResultFromApi(ApiSearchResponse response, Uri baseUrl) => SfmSearchResult(
  hits: [
    for (final hit in response.hits)
      SfmSearchHit(
        file: fileFromApi(hit.file, baseUrl),
        score: hit.score,
        matches: [
          for (final m in hit.matches)
            SfmSearchMatch(
              chunkId: m.chunkId,
              kind: _matchKind(m.kind),
              text: m.text,
              locator: locatorFromApi(m.locator),
              score: m.score,
            ),
        ],
      ),
  ],
  applied: filtersFromApi(response.appliedFilters),
  inferred: filtersFromApi(response.inferredFilters),
  degraded: [for (final d in response.degraded) degradedFromApi(d)],
  nextCursor: response.nextCursor,
);

SfmAskSource askSourceFromApi(ApiAskSource source) => SfmAskSource(
  number: source.number,
  nodeId: source.nodeId,
  chunkId: source.chunkId,
  fileName: source.fileName,
  title: source.title,
  kind: _matchKind(source.kind),
  text: source.text,
  locator: locatorFromApi(source.locator),
);

/// The citations come ascending, without repeats.
SfmAskDone askDoneFromApi(ApiAskDoneEvent done) => SfmAskDone(
  outcome: _value(done.outcome) == 'no_sources' ? SfmAskOutcome.noSources : SfmAskOutcome.answered,
  inputTokens: done.usage.inputTokens,
  outputTokens: done.usage.outputTokens,
  degraded: [for (final d in done.degraded) degradedFromApi(d)],
  citations: {...done.citations}.toList()..sort(),
);

// --- AI administration ---

SfmAiPreset presetFromApi(ApiAiPreset preset) => SfmAiPreset(
  id: preset.id,
  name: preset.name,
  tier: preset.tier,
  cloud: _value(preset.kind) == 'cloud',
  defaultBaseUrl: preset.baseUrl,
  needsKey: _value(preset.auth) != 'none',
  roles: {for (final r in preset.roles) ?aiRoleFromApi(r.role): _value(r.adapter)},
  discoversModels: preset.discoversModels,
  loadOnDemand: preset.loadOnDemand,
  privacyNote: preset.privacyNote,
  notes: preset.notes,
);

SfmBudgetMode _budgetMode(Object mode) =>
    _byValue(SfmBudgetMode.values, _value(mode), SfmBudgetMode.unlimited);

Map<SfmAiRole, SfmAiBudget> _budgetsFromApi(ApiAiBudgets budgets) => {
  for (final (role, budget) in [
    (SfmAiRole.chat, budgets.chat),
    (SfmAiRole.vision, budgets.vision),
    (SfmAiRole.asr, budgets.asr),
    (SfmAiRole.embed, budgets.embed),
    (SfmAiRole.rerank, budgets.rerank),
  ])
    if (budget != null) role: SfmAiBudget(_budgetMode(budget.mode), limit: budget.limit),
};

ApiAiBudgets? _budgetsToApi(Map<SfmAiRole, SfmAiBudget>? budgets) {
  if (budgets == null) {
    return null;
  }
  ApiAiBudget? one(SfmAiRole role) => switch (budgets[role]) {
    null => null,
    final b => ApiAiBudget(
      mode: _generated(ApiAiBudgetModeEnum.values, b.mode.name)!,
      limit: b.limit,
    ),
  };
  return ApiAiBudgets(
    chat: one(SfmAiRole.chat),
    vision: one(SfmAiRole.vision),
    asr: one(SfmAiRole.asr),
    embed: one(SfmAiRole.embed),
    rerank: one(SfmAiRole.rerank),
  );
}

SfmAiConnection connectionFromApi(ApiAiConnection connection) => SfmAiConnection(
  id: connection.id,
  name: connection.name,
  presetId: connection.preset,
  baseUrl: connection.baseUrl,
  hasCredential: connection.hasCredential,
  // A locality this app cannot read does not pass for local.
  locality: _value(connection.locality) == 'local' ? SfmAiLocality.local : SfmAiLocality.external,
  externalConfirmed: connection.externalConfirmed,
  maxConcurrency: connection.maxConcurrency,
  requestsPerMinute: connection.requestsPerMinute,
  budgets: _budgetsFromApi(connection.budgets),
  enabled: connection.enabled,
  health: _byValue(SfmAiHealth.values, _value(connection.health), SfmAiHealth.unknown),
  healthError: connection.healthError,
  healthCheckedAt: connection.healthCheckedAt?.toUtc(),
);

/// name and presetId are required (ArgumentError).
ApiAiConnectionCreate connectionCreateToApi(SfmAiConnectionInput input) {
  final name = input.name;
  final presetId = input.presetId;
  if (name == null || presetId == null) {
    throw ArgumentError('a new connection needs a name and a preset');
  }
  return ApiAiConnectionCreate(
    name: name,
    preset: presetId,
    baseUrl: input.baseUrl,
    apiKey: input.apiKey,
    budgets: _budgetsToApi(input.budgets),
    enabled: input.enabled,
    maxConcurrency: input.maxConcurrency,
    requestsPerMinute: input.requestsPerMinute,
    confirmExternal: input.confirmExternal ? true : null,
  );
}

ApiAiConnectionUpdate connectionUpdateToApi(SfmAiConnectionInput input) => ApiAiConnectionUpdate(
  name: input.name,
  baseUrl: input.baseUrl,
  apiKey: input.apiKey,
  budgets: _budgetsToApi(input.budgets),
  enabled: input.enabled,
  maxConcurrency: input.maxConcurrency,
  requestsPerMinute: input.requestsPerMinute,
  confirmExternal: input.confirmExternal ? true : null,
);

/// The profile's values as section.field (a map such as reasoning or query_params is one value),
/// sorted by path, each with where it came from.
List<SfmAiProfileValue> _profile(ApiAiModel model) {
  final sources = {for (final e in model.profileSources.entries) e.key: _value(e.value)};
  return [
    for (final MapEntry(key: section, value: fields) in model.profile.toJson().entries)
      if (fields is Map<String, Object?>)
        for (final MapEntry(:key, :value) in fields.entries)
          if (value != null)
            SfmAiProfileValue(
              path: '$section.$key',
              value: value,
              source: sources['$section.$key'],
            ),
  ]..sort((a, b) => a.path.compareTo(b.path));
}

SfmAiModel modelFromApi(ApiAiModel model) => SfmAiModel(
  id: model.id,
  connectionId: model.connectionId,
  name: model.name,
  roles: {for (final r in model.roles) ?aiRoleFromApi(r)},
  family: model.family,
  profile: _profile(model),
  missing: model.missing,
  failing: model.failing,
  failingError: model.failingError,
  probes: {for (final p in model.probes) ?aiRoleFromApi(p.role): probeFromApi(p)},
);

SfmAiDiscoveredModel discoveredModelFromApi(ApiAiDiscoveredModel model) => SfmAiDiscoveredModel(
  name: model.name,
  roles: {for (final r in model.roles) ?aiRoleFromApi(r)},
  family: model.family,
  registered: model.registered,
);

/// A probe of a role this app does not know is an ArgumentError (lists drop those first).
SfmAiProbe probeFromApi(ApiAiProbe probe) => SfmAiProbe(
  role: aiRoleFromApi(probe.role) ?? (throw ArgumentError.value(probe.role, 'role')),
  outcome: switch (_value(probe.outcome)) {
    'passed' => SfmProbeOutcome.passed,
    'failed' => SfmProbeOutcome.failed,
    _ => SfmProbeOutcome.error,
  },
  latency: Duration(milliseconds: probe.latencyMs),
  error: probe.error,
  checks: [for (final c in probe.checks) SfmAiProbeCheck(name: c.name, ok: c.ok, detail: c.detail)],
  createdAt: probe.createdAt.toUtc(),
);

/// A binding of a role this app does not know is an ArgumentError (lists drop those first).
SfmAiRoleBinding bindingFromApi(ApiAiRoleBinding binding) => SfmAiRoleBinding(
  role: aiRoleFromApi(binding.role) ?? (throw ArgumentError.value(binding.role, 'role')),
  modelId: binding.modelId,
  concurrency: binding.concurrency,
  status:
      _roleStatusFromApi(binding.status) ??
      (throw ArgumentError.value(binding.status.role, 'role')),
);

const _dataKinds = {
  'file_text': SfmAiDataKind.fileText,
  'notes': SfmAiDataKind.notes,
  'questions_with_passages': SfmAiDataKind.questionsWithPassages,
  'images': SfmAiDataKind.images,
  'video_frames': SfmAiDataKind.videoFrames,
  'audio': SfmAiDataKind.audio,
  'passages': SfmAiDataKind.passages,
  'queries': SfmAiDataKind.queries,
  'candidate_passages': SfmAiDataKind.candidatePassages,
};

SfmAiPreview previewFromApi(ApiAiRolePreview preview) => SfmAiPreview(
  role: aiRoleFromApi(preview.role) ?? (throw ArgumentError.value(preview.role, 'role')),
  modelId: preview.modelId,
  external: preview.external_,
  provider: preview.provider,
  sends: [
    ...{for (final s in preview.sends) _dataKinds[_value(s)] ?? SfmAiDataKind.other},
  ],
  needsExternalConfirmation: preview.needsExternalConfirmation,
  needsEstimateConfirmation: preview.needsEstimateConfirmation,
  estimate: SfmAiEstimate(
    calls: preview.estimate.calls,
    units: preview.estimate.units,
    unit:
        const {'audio_seconds': SfmAiUnit.audioSeconds, 'documents': SfmAiUnit.documents}[_value(
          preview.estimate.unit,
        )] ??
        SfmAiUnit.tokens,
    cost: preview.estimate.cost,
    exceedsBudget: preview.estimate.exceedsBudget ?? false,
  ),
);

/// Rows and budgets of roles this app does not know are dropped.
SfmAiUsageReport usageFromApi(ApiAiUsageReport report) => SfmAiUsageReport(
  rows: [
    for (final r in report.items)
      if (aiRoleFromApi(r.role) case final role?)
        SfmAiUsageRow(
          day: _day(r.day),
          connectionId: r.connectionId,
          modelId: r.modelId,
          role: role,
          background: r.background,
          requests: r.requests,
          inputTokens: r.inputTokens,
          outputTokens: r.outputTokens,
          audioSeconds: r.audioSeconds,
          documents: r.documents,
          estimatedCost: r.estimatedCost,
        ),
  ],
  budgets: [
    for (final b in report.budgets)
      if (aiRoleFromApi(b.role) case final role?)
        SfmAiBudgetState(
          connectionId: b.connectionId,
          role: role,
          mode: _budgetMode(b.mode),
          limit: b.limit,
          used: b.used,
          exhausted: b.exhausted,
        ),
  ],
);

SfmAiSettings aiSettingsFromApi(ApiAiSettings settings) => SfmAiSettings(
  queryUnderstanding: _byValue(
    SfmQueryUnderstanding.values,
    _value(settings.queryUnderstanding),
    SfmQueryUnderstanding.auto,
  ),
  effective: settings.queryUnderstandingEffective,
);

ApiAiSettingsUpdateQueryUnderstandingEnum queryUnderstandingToApi(SfmQueryUnderstanding mode) =>
    _generated(ApiAiSettingsUpdateQueryUnderstandingEnum.values, mode.name)!;

// --- Index and queue ---

/// An unknown state reads as unavailable.
SfmIndexStatus indexStatusFromApi(ApiIndexStatus status) => SfmIndexStatus(
  state: _byValue(SfmIndexState.values, _value(status.state), SfmIndexState.unavailable),
  coverage: status.coverage,
  reindexRequired: status.reindexRequired == null ? null : _value(status.reindexRequired!),
  targets: [
    for (final t in status.targets)
      SfmIndexTarget(
        id: t.id,
        state: _value(t.state),
        embedModel: t.embedModel,
        dimension: t.dimension,
        quantization: _value(t.quantization),
        coverage: t.coverage,
        points: t.points,
        densePoints: t.densePoints,
        cursorLag: t.cursorLag,
        filled: t.filled,
        denseBlocked: t.denseBlocked,
        createdAt: t.createdAt.toUtc(),
        activatedAt: t.activatedAt?.toUtc(),
      ),
  ],
  estimate: SfmIndexEstimate(
    points: status.estimate.points,
    tokens: status.estimate.tokens,
    calls: status.estimate.calls,
  ),
);

Duration _seconds(double seconds) => Duration(milliseconds: (seconds * 1000).round());

SfmQueueStats queueStatsFromApi(ApiQueueStats stats) => SfmQueueStats(
  kinds: [
    for (final k in stats.kinds)
      SfmQueueKind(
        kind: k.kind,
        queued: k.queued,
        running: k.running,
        parked: k.parked,
        failed: k.failed,
        done: k.done,
        oldestQueued: _seconds(k.oldestQueuedSeconds),
      ),
  ],
  parked: {for (final p in stats.parked) p.reason: p.jobs},
  oldestQueued: _seconds(stats.oldestQueuedSeconds),
);
