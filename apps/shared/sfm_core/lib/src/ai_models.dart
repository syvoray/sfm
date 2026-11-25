// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// The app's types of the AI features: the AI's status and administration (P04), the files'
/// insights, the taxonomy and the notes (P05), search and Ask (P06, P07), the index and the queue
/// (P06, P02 part B). Immutable, with value semantics.
library;

import 'models.dart';
import 'value.dart';

/// Equality, hash and description over the fields of the types below.
abstract class _Value {
  const _Value();

  Map<String, Object?> get _fields;

  @override
  bool operator ==(Object other) =>
      other.runtimeType == runtimeType && fieldsEqual((other as _Value)._fields, _fields);

  @override
  int get hashCode => Object.hash(runtimeType, fieldsHash(_fields));

  @override
  String toString() => describe('$runtimeType', _fields);
}

// --- AI status (P04) ---

enum SfmAiRole { chat, vision, asr, embed, rerank }

enum SfmAiLocality { local, external }

class SfmAiRoleStatus extends _Value {
  const SfmAiRoleStatus({
    required this.role,
    required this.bound,
    required this.available,
    this.locality,
    required this.provider,
    required this.model,
    this.reason,
  });

  final SfmAiRole role;
  final bool bound;
  final bool available;
  final SfmAiLocality? locality;
  final String provider;
  final String model;

  /// The contract value (not_configured, needs_confirmation, ...); null while available.
  final String? reason;

  @override
  Map<String, Object?> get _fields => {
    'role': role,
    'bound': bound,
    'available': available,
    'locality': locality,
    'provider': provider,
    'model': model,
    'reason': reason,
  };
}

class SfmAiStatus extends _Value {
  const SfmAiStatus({required this.roles, required this.queryUnderstanding});

  /// In the order of SfmAiRole; roles this app does not know are dropped.
  final List<SfmAiRoleStatus> roles;
  final bool queryUnderstanding;

  /// The status of [role]; an unbound, unavailable not_configured status when absent.
  SfmAiRoleStatus role(SfmAiRole role) =>
      roles.where((r) => r.role == role).firstOrNull ??
      SfmAiRoleStatus(
        role: role,
        bound: false,
        available: false,
        provider: '',
        model: '',
        reason: 'not_configured',
      );

  @override
  Map<String, Object?> get _fields => {'roles': roles, 'queryUnderstanding': queryUnderstanding};
}

enum SfmAiOriginKind { off, local, external, mixed }

class SfmAiOriginSummary extends _Value {
  const SfmAiOriginSummary({required this.kind, required this.providers, required this.attention});

  /// off: no role bound; local/external: every bound role is; mixed otherwise.
  final SfmAiOriginKind kind;

  /// The distinct provider labels of the bound roles, in role order.
  final List<String> providers;

  /// A bound role is unavailable.
  final bool attention;

  @override
  Map<String, Object?> get _fields => {
    'kind': kind,
    'providers': providers,
    'attention': attention,
  };
}

/// Where the AI runs, for the origin badge: only bound roles count.
SfmAiOriginSummary summarizeAiOrigin(SfmAiStatus status) {
  final bound = status.roles.where((r) => r.bound).toList();
  if (bound.isEmpty) {
    return const SfmAiOriginSummary(kind: SfmAiOriginKind.off, providers: [], attention: false);
  }
  // A role whose locality this app cannot read does not pass for local.
  final external = bound.where((r) => r.locality != SfmAiLocality.local).length;
  return SfmAiOriginSummary(
    kind: external == 0
        ? SfmAiOriginKind.local
        : external == bound.length
        ? SfmAiOriginKind.external
        : SfmAiOriginKind.mixed,
    providers: [
      ...{for (final r in bound) r.provider},
    ],
    attention: bound.any((r) => !r.available),
  );
}

enum SfmAiDataKind {
  fileText,
  notes,
  questionsWithPassages,
  images,
  videoFrames,
  audio,
  passages,
  queries,
  candidatePassages,

  /// A kind this app does not know yet: still named, as other data, where the app says what
  /// leaves.
  other,
}

/// What a role sends to its provider, as P04's preview lists it (spec §9.7), for screens that must
/// ask before a preview exists.
List<SfmAiDataKind> aiDataSentBy(SfmAiRole role) => switch (role) {
  SfmAiRole.chat => const [
    SfmAiDataKind.fileText,
    SfmAiDataKind.notes,
    SfmAiDataKind.questionsWithPassages,
  ],
  SfmAiRole.vision => const [SfmAiDataKind.images, SfmAiDataKind.videoFrames],
  SfmAiRole.asr => const [SfmAiDataKind.audio],
  SfmAiRole.embed => const [SfmAiDataKind.passages, SfmAiDataKind.queries],
  SfmAiRole.rerank => const [SfmAiDataKind.queries, SfmAiDataKind.candidatePassages],
};

// --- AI administration (P04) ---

enum SfmBudgetMode { unlimited, units, cost }

class SfmAiBudget extends _Value {
  const SfmAiBudget(this.mode, {this.limit});

  final SfmBudgetMode mode;
  final double? limit;

  @override
  Map<String, Object?> get _fields => {'mode': mode, 'limit': limit};
}

class SfmAiPreset extends _Value {
  const SfmAiPreset({
    required this.id,
    required this.name,
    required this.tier,
    required this.cloud,
    required this.defaultBaseUrl,
    required this.needsKey,
    required this.roles,
    required this.discoversModels,
    required this.loadOnDemand,
    this.privacyNote,
    this.notes,
  });

  final String id;
  final String name;
  final int tier;
  final bool cloud;
  final String defaultBaseUrl;

  /// Its auth is not "none".
  final bool needsKey;

  /// The adapter of each role the preset serves.
  final Map<SfmAiRole, String> roles;
  final bool discoversModels;
  final bool loadOnDemand;
  final String? privacyNote;
  final String? notes;

  @override
  Map<String, Object?> get _fields => {
    'id': id,
    'name': name,
    'tier': tier,
    'cloud': cloud,
    'defaultBaseUrl': defaultBaseUrl,
    'needsKey': needsKey,
    'roles': roles,
    'discoversModels': discoversModels,
    'loadOnDemand': loadOnDemand,
    'privacyNote': privacyNote,
    'notes': notes,
  };
}

enum SfmAiHealth { unknown, up, down }

class SfmAiConnection extends _Value {
  const SfmAiConnection({
    required this.id,
    required this.name,
    required this.presetId,
    required this.baseUrl,
    required this.hasCredential,
    required this.locality,
    required this.externalConfirmed,
    required this.maxConcurrency,
    required this.requestsPerMinute,
    required this.budgets,
    required this.enabled,
    required this.health,
    this.healthError,
    this.healthCheckedAt,
  });

  final String id;
  final String name;
  final String presetId;
  final String baseUrl;
  final bool hasCredential;
  final SfmAiLocality locality;
  final bool externalConfirmed;
  final int maxConcurrency;
  final int requestsPerMinute;
  final Map<SfmAiRole, SfmAiBudget> budgets;
  final bool enabled;
  final SfmAiHealth health;
  final String? healthError;
  final DateTime? healthCheckedAt;

  /// External and not confirmed.
  bool get needsConfirmation => locality == SfmAiLocality.external && !externalConfirmed;

  @override
  Map<String, Object?> get _fields => {
    'id': id,
    'name': name,
    'presetId': presetId,
    'baseUrl': baseUrl,
    'hasCredential': hasCredential,
    'locality': locality,
    'externalConfirmed': externalConfirmed,
    'maxConcurrency': maxConcurrency,
    'requestsPerMinute': requestsPerMinute,
    'budgets': budgets,
    'enabled': enabled,
    'health': health,
    'healthError': healthError,
    'healthCheckedAt': healthCheckedAt,
  };
}

/// What a connection is made or changed with; null leaves a field as it is.
class SfmAiConnectionInput extends _Value {
  const SfmAiConnectionInput({
    this.name,
    this.presetId,
    this.baseUrl,
    this.apiKey,
    this.budgets,
    this.enabled,
    this.confirmExternal = false,
    this.maxConcurrency,
    this.requestsPerMinute,
  });

  final String? name;
  final String? presetId;
  final String? baseUrl;

  /// "" removes the stored key on update.
  final String? apiKey;
  final Map<SfmAiRole, SfmAiBudget>? budgets;
  final bool? enabled;
  final bool confirmExternal;
  final int? maxConcurrency;
  final int? requestsPerMinute;

  @override
  Map<String, Object?> get _fields => {
    'name': name,
    'presetId': presetId,
    'baseUrl': baseUrl,
    'apiKey': apiKey == null ? null : '***', // never in a description
    'budgets': budgets,
    'enabled': enabled,
    'confirmExternal': confirmExternal,
    'maxConcurrency': maxConcurrency,
    'requestsPerMinute': requestsPerMinute,
  };

  // The key itself takes part in equality, not in the description.
  @override
  bool operator ==(Object other) =>
      other is SfmAiConnectionInput && other.apiKey == apiKey && super == other;

  @override
  int get hashCode => Object.hash(super.hashCode, apiKey);
}

enum SfmProbeOutcome { passed, failed, error }

class SfmAiProbeCheck extends _Value {
  const SfmAiProbeCheck({required this.name, required this.ok, this.detail});

  final String name;
  final bool ok;
  final String? detail;

  @override
  Map<String, Object?> get _fields => {'name': name, 'ok': ok, 'detail': detail};
}

class SfmAiProbe extends _Value {
  const SfmAiProbe({
    required this.role,
    required this.outcome,
    required this.latency,
    required this.error,
    required this.checks,
    required this.createdAt,
  });

  final SfmAiRole role;
  final SfmProbeOutcome outcome;
  final Duration latency;
  final String error;
  final List<SfmAiProbeCheck> checks;
  final DateTime createdAt;

  @override
  Map<String, Object?> get _fields => {
    'role': role,
    'outcome': outcome,
    'latency': latency,
    'error': error,
    'checks': checks,
    'createdAt': createdAt,
  };
}

/// One value of a model's profile, flattened to a dotted path, and where it came from (spec
/// §9.2).
class SfmAiProfileValue extends _Value {
  const SfmAiProfileValue({required this.path, required this.value, this.source});

  final String path;
  final Object value;
  final String? source;

  @override
  Map<String, Object?> get _fields => {'path': path, 'value': value, 'source': source};
}

class SfmAiModel extends _Value {
  const SfmAiModel({
    required this.id,
    required this.connectionId,
    required this.name,
    required this.roles,
    required this.family,
    required this.profile,
    required this.missing,
    required this.failing,
    this.failingError,
    required this.probes,
  });

  final String id;
  final String connectionId;
  final String name;
  final Set<SfmAiRole> roles;
  final String family;

  /// Sorted by path.
  final List<SfmAiProfileValue> profile;
  final bool missing;
  final bool failing;
  final String? failingError;

  /// The latest test of each role.
  final Map<SfmAiRole, SfmAiProbe> probes;

  @override
  Map<String, Object?> get _fields => {
    'id': id,
    'connectionId': connectionId,
    'name': name,
    'roles': roles,
    'family': family,
    'profile': profile,
    'missing': missing,
    'failing': failing,
    'failingError': failingError,
    'probes': probes,
  };
}

class SfmAiDiscoveredModel extends _Value {
  const SfmAiDiscoveredModel({
    required this.name,
    required this.roles,
    required this.family,
    required this.registered,
  });

  final String name;
  final Set<SfmAiRole> roles;
  final String family;
  final bool registered;

  @override
  Map<String, Object?> get _fields => {
    'name': name,
    'roles': roles,
    'family': family,
    'registered': registered,
  };
}

class SfmAiRoleBinding extends _Value {
  const SfmAiRoleBinding({
    required this.role,
    this.modelId,
    required this.concurrency,
    required this.status,
  });

  final SfmAiRole role;
  final String? modelId;
  final int concurrency;
  final SfmAiRoleStatus status;

  @override
  Map<String, Object?> get _fields => {
    'role': role,
    'modelId': modelId,
    'concurrency': concurrency,
    'status': status,
  };
}

enum SfmAiUnit { tokens, audioSeconds, documents }

class SfmAiEstimate extends _Value {
  const SfmAiEstimate({
    required this.calls,
    required this.units,
    required this.unit,
    this.cost,
    required this.exceedsBudget,
  });

  final int calls;
  final double units;
  final SfmAiUnit unit;
  final double? cost;
  final bool exceedsBudget;

  @override
  Map<String, Object?> get _fields => {
    'calls': calls,
    'units': units,
    'unit': unit,
    'cost': cost,
    'exceedsBudget': exceedsBudget,
  };
}

class SfmAiPreview extends _Value {
  const SfmAiPreview({
    required this.role,
    required this.modelId,
    required this.external,
    required this.provider,
    required this.sends,
    required this.needsExternalConfirmation,
    required this.needsEstimateConfirmation,
    required this.estimate,
  });

  final SfmAiRole role;
  final String modelId;
  final bool external;
  final String provider;
  final List<SfmAiDataKind> sends;
  final bool needsExternalConfirmation;
  final bool needsEstimateConfirmation;
  final SfmAiEstimate estimate;

  @override
  Map<String, Object?> get _fields => {
    'role': role,
    'modelId': modelId,
    'external': external,
    'provider': provider,
    'sends': sends,
    'needsExternalConfirmation': needsExternalConfirmation,
    'needsEstimateConfirmation': needsEstimateConfirmation,
    'estimate': estimate,
  };
}

class SfmAiUsageRow extends _Value {
  const SfmAiUsageRow({
    required this.day,
    required this.connectionId,
    required this.modelId,
    required this.role,
    required this.background,
    required this.requests,
    required this.inputTokens,
    required this.outputTokens,
    required this.audioSeconds,
    required this.documents,
    required this.estimatedCost,
  });

  /// UTC midnight.
  final DateTime day;
  final String connectionId;
  final String modelId;
  final SfmAiRole role;
  final bool background;
  final int requests;
  final int inputTokens;
  final int outputTokens;
  final double audioSeconds;
  final int documents;
  final double estimatedCost;

  @override
  Map<String, Object?> get _fields => {
    'day': day,
    'connectionId': connectionId,
    'modelId': modelId,
    'role': role,
    'background': background,
    'requests': requests,
    'inputTokens': inputTokens,
    'outputTokens': outputTokens,
    'audioSeconds': audioSeconds,
    'documents': documents,
    'estimatedCost': estimatedCost,
  };
}

class SfmAiBudgetState extends _Value {
  const SfmAiBudgetState({
    required this.connectionId,
    required this.role,
    required this.mode,
    this.limit,
    required this.used,
    required this.exhausted,
  });

  final String connectionId;
  final SfmAiRole role;
  final SfmBudgetMode mode;
  final double? limit;
  final double used;
  final bool exhausted;

  @override
  Map<String, Object?> get _fields => {
    'connectionId': connectionId,
    'role': role,
    'mode': mode,
    'limit': limit,
    'used': used,
    'exhausted': exhausted,
  };
}

class SfmAiUsageReport extends _Value {
  const SfmAiUsageReport({required this.rows, required this.budgets});

  final List<SfmAiUsageRow> rows;
  final List<SfmAiBudgetState> budgets;

  @override
  Map<String, Object?> get _fields => {'rows': rows, 'budgets': budgets};
}

enum SfmQueryUnderstanding { auto, on, off }

class SfmAiSettings extends _Value {
  const SfmAiSettings({required this.queryUnderstanding, required this.effective});

  final SfmQueryUnderstanding queryUnderstanding;
  final bool effective;

  @override
  Map<String, Object?> get _fields => {
    'queryUnderstanding': queryUnderstanding,
    'effective': effective,
  };
}

// --- File insights and taxonomy (P05) ---

enum SfmSensitivity { none, personal, financial, health, credentials }

class SfmEntities extends _Value {
  const SfmEntities({
    this.people = const [],
    this.organizations = const [],
    this.places = const [],
    this.products = const [],
  });

  final List<String> people;
  final List<String> organizations;
  final List<String> places;
  final List<String> products;

  bool get isEmpty => people.isEmpty && organizations.isEmpty && places.isEmpty && products.isEmpty;

  @override
  Map<String, Object?> get _fields => {
    'people': people,
    'organizations': organizations,
    'places': places,
    'products': products,
  };
}

class SfmKeyDate extends _Value {
  const SfmKeyDate({required this.date, required this.label});

  /// UTC midnight.
  final DateTime date;
  final String label;

  @override
  Map<String, Object?> get _fields => {'date': date, 'label': label};
}

class SfmAmount extends _Value {
  const SfmAmount({required this.value, required this.currency, required this.label});

  final double value;
  final String currency;
  final String label;

  @override
  Map<String, Object?> get _fields => {'value': value, 'currency': currency, 'label': label};
}

class SfmAnalysis extends _Value {
  const SfmAnalysis({
    required this.versionId,
    required this.title,
    required this.summary,
    required this.category,
    required this.docType,
    required this.language,
    required this.entities,
    required this.keyDates,
    required this.amounts,
    required this.sensitivity,
    required this.suggestedName,
    required this.confidence,
    required this.model,
    required this.userFields,
    required this.updatedAt,
  });

  final String versionId;
  final String title;
  final String summary;
  final String category;
  final String docType;
  final String language;
  final SfmEntities entities;
  final List<SfmKeyDate> keyDates;
  final List<SfmAmount> amounts;
  final SfmSensitivity sensitivity;
  final String suggestedName;
  final double confidence;
  final String model;

  /// title, summary, category, doc_type, suggested_name: corrected by hand.
  final Set<String> userFields;
  final DateTime updatedAt;

  @override
  Map<String, Object?> get _fields => {
    'versionId': versionId,
    'title': title,
    'summary': summary,
    'category': category,
    'docType': docType,
    'language': language,
    'entities': entities,
    'keyDates': keyDates,
    'amounts': amounts,
    'sensitivity': sensitivity,
    'suggestedName': suggestedName,
    'confidence': confidence,
    'model': model,
    'userFields': userFields,
    'updatedAt': updatedAt,
  };
}

/// What the user corrects in an analysis; null leaves a field as it is.
class SfmAnalysisCorrection extends _Value {
  const SfmAnalysisCorrection({
    this.title,
    this.summary,
    this.category,
    this.docType,
    this.dismissSuggestedName = false,
  });

  final String? title;
  final String? summary;
  final String? category;
  final String? docType;
  final bool dismissSuggestedName;

  @override
  Map<String, Object?> get _fields => {
    'title': title,
    'summary': summary,
    'category': category,
    'docType': docType,
    'dismissSuggestedName': dismissSuggestedName,
  };
}

class SfmExtractedPage extends _Value {
  const SfmExtractedPage({required this.page, required this.text, required this.needsVision});

  final int page;
  final String text;
  final bool needsVision;

  @override
  Map<String, Object?> get _fields => {'page': page, 'text': text, 'needsVision': needsVision};
}

class SfmExtractedText extends _Value {
  const SfmExtractedText({required this.pages, required this.truncated});

  final List<SfmExtractedPage> pages;
  final bool truncated;

  @override
  Map<String, Object?> get _fields => {'pages': pages, 'truncated': truncated};
}

class SfmTranscriptSegment extends _Value {
  const SfmTranscriptSegment({required this.start, required this.end, required this.text});

  final Duration start;
  final Duration end;
  final String text;

  @override
  Map<String, Object?> get _fields => {'start': start, 'end': end, 'text': text};
}

class SfmTranscript extends _Value {
  const SfmTranscript({required this.language, required this.segments});

  final String language;
  final List<SfmTranscriptSegment> segments;

  @override
  Map<String, Object?> get _fields => {'language': language, 'segments': segments};
}

class SfmTaxonomyCategory extends _Value {
  const SfmTaxonomyCategory({required this.key, required this.label, this.description});

  final String key;
  final String label;
  final String? description;

  @override
  Map<String, Object?> get _fields => {'key': key, 'label': label, 'description': description};
}

/// POST /v1/admin/reanalyze (contract §4.14): what analysing the matching files again costs,
/// and, once sent with dry_run false, how many were queued.
class SfmReanalyzeEstimate extends _Value {
  const SfmReanalyzeEstimate({
    required this.files,
    required this.calls,
    required this.inputTokens,
    required this.external,
    this.queued,
  });

  final int files;
  final int calls;
  final int inputTokens;

  /// The chat function is bound to an external provider: the files' content leaves the server.
  final bool external;

  /// Null in the estimate (dry_run).
  final int? queued;

  @override
  Map<String, Object?> get _fields => {
    'files': files,
    'calls': calls,
    'inputTokens': inputTokens,
    'external': external,
    'queued': queued,
  };
}

// --- Notes (P05) ---

enum SfmNoteKind { text, voice }

enum SfmTranscriptStatus { pending, done, failed, noModel }

class SfmNote extends _Value {
  const SfmNote({
    required this.id,
    required this.nodeId,
    required this.authorId,
    required this.kind,
    required this.text,
    this.transcriptStatus,
    this.duration,
    this.audioUrl,
    required this.createdAt,
    required this.updatedAt,
  });

  final String id;
  final String nodeId;
  final String authorId;
  final SfmNoteKind kind;

  /// The note, or the transcript of a voice note.
  final String text;
  final SfmTranscriptStatus? transcriptStatus;
  final Duration? duration;

  /// Absolute, signed for a few hours.
  final Uri? audioUrl;
  final DateTime createdAt;
  final DateTime updatedAt;

  bool get isVoice => kind == SfmNoteKind.voice;

  @override
  Map<String, Object?> get _fields => {
    'id': id,
    'nodeId': nodeId,
    'authorId': authorId,
    'kind': kind,
    'text': text,
    'transcriptStatus': transcriptStatus,
    'duration': duration,
    'audioUrl': audioUrl,
    'createdAt': createdAt,
    'updatedAt': updatedAt,
  };
}

// --- Search and Ask (P06, P07) ---

/// Where in a file a passage is: a page, a stretch of a recording, or a note.
class SfmLocator extends _Value {
  const SfmLocator({this.page, this.start, this.end, this.noteId});

  final int? page;
  final Duration? start;
  final Duration? end;
  final String? noteId;

  @override
  Map<String, Object?> get _fields => {'page': page, 'start': start, 'end': end, 'noteId': noteId};
}

enum SfmDateField { createdAt, updatedAt, capturedAt }

class SfmDateRange extends _Value {
  const SfmDateRange({required this.field, this.from, this.to});

  final SfmDateField field;
  final DateTime? from;
  final DateTime? to;

  @override
  Map<String, Object?> get _fields => {'field': field, 'from': from, 'to': to};
}

enum SfmFilterField { folder, mediaKind, category, tag, mime, language, hasNotes, date }

/// One removable value of a filter set: a media kind, a category, a tag, a MIME type, or a whole
/// single-valued field.
class SfmFilterValue extends _Value {
  const SfmFilterValue(this.field, [this.value]);

  final SfmFilterField field;
  final String? value;

  @override
  Map<String, Object?> get _fields => {'field': field, 'value': value};
}

class SfmSearchFilters extends _Value {
  const SfmSearchFilters({
    this.folderId,
    this.mediaKinds = const [],
    this.categories = const [],
    this.tags = const [],
    this.mime = const [],
    this.language,
    this.hasNotes,
    this.date,
  });

  final String? folderId;
  final List<SfmMediaKind> mediaKinds;
  final List<String> categories;
  final List<String> tags;
  final List<String> mime;
  final String? language;
  final bool? hasNotes;
  final SfmDateRange? date;

  bool get isEmpty => values.isEmpty;

  /// Every removable value, in the order: folder, media kinds, categories, tags, MIME types,
  /// language, has-notes, date.
  List<SfmFilterValue> get values => [
    if (folderId != null) const SfmFilterValue(SfmFilterField.folder),
    for (final k in mediaKinds) SfmFilterValue(SfmFilterField.mediaKind, k.name),
    for (final c in categories) SfmFilterValue(SfmFilterField.category, c),
    for (final t in tags) SfmFilterValue(SfmFilterField.tag, t),
    for (final m in mime) SfmFilterValue(SfmFilterField.mime, m),
    if (language != null) const SfmFilterValue(SfmFilterField.language),
    if (hasNotes != null) const SfmFilterValue(SfmFilterField.hasNotes),
    if (date != null) const SfmFilterValue(SfmFilterField.date),
  ];

  /// The same filters without [value].
  SfmSearchFilters without(SfmFilterValue value) {
    List<T> drop<T>(List<T> list, String Function(T) name) => [
      for (final x in list)
        if (name(x) != value.value) x,
    ];
    return SfmSearchFilters(
      folderId: value.field == SfmFilterField.folder ? null : folderId,
      mediaKinds: value.field == SfmFilterField.mediaKind
          ? drop(mediaKinds, (k) => k.name)
          : mediaKinds,
      categories: value.field == SfmFilterField.category ? drop(categories, (c) => c) : categories,
      tags: value.field == SfmFilterField.tag ? drop(tags, (t) => t) : tags,
      mime: value.field == SfmFilterField.mime ? drop(mime, (m) => m) : mime,
      language: value.field == SfmFilterField.language ? null : language,
      hasNotes: value.field == SfmFilterField.hasNotes ? null : hasNotes,
      date: value.field == SfmFilterField.date ? null : date,
    );
  }

  @override
  Map<String, Object?> get _fields => {
    'folderId': folderId,
    'mediaKinds': mediaKinds,
    'categories': categories,
    'tags': tags,
    'mime': mime,
    'language': language,
    'hasNotes': hasNotes,
    'date': date,
  };
}

enum SfmMatchKind { card, content, transcript, visual, note }

class SfmSearchMatch extends _Value {
  const SfmSearchMatch({
    required this.chunkId,
    required this.kind,
    required this.text,
    required this.locator,
    required this.score,
  });

  final String chunkId;
  final SfmMatchKind kind;
  final String text;
  final SfmLocator locator;
  final double score;

  @override
  Map<String, Object?> get _fields => {
    'chunkId': chunkId,
    'kind': kind,
    'text': text,
    'locator': locator,
    'score': score,
  };
}

class SfmSearchHit extends _Value {
  const SfmSearchHit({required this.file, required this.score, required this.matches});

  final SfmFile file;
  final double score;
  final List<SfmSearchMatch> matches;

  @override
  Map<String, Object?> get _fields => {'file': file, 'score': score, 'matches': matches};
}

enum SfmDegradedCode { rerankUnavailable, embedUnavailable, reindexing, denseIncomplete, unknown }

class SfmDegraded extends _Value {
  const SfmDegraded(this.code, {this.coverage});

  final SfmDegradedCode code;
  final double? coverage;

  @override
  Map<String, Object?> get _fields => {'code': code, 'coverage': coverage};
}

class SfmSearchResult extends _Value {
  const SfmSearchResult({
    required this.hits,
    required this.applied,
    required this.inferred,
    required this.degraded,
    this.nextCursor,
  });

  final List<SfmSearchHit> hits;
  final SfmSearchFilters applied;
  final SfmSearchFilters inferred;
  final List<SfmDegraded> degraded;
  final String? nextCursor;

  @override
  Map<String, Object?> get _fields => {
    'hits': hits,
    'applied': applied,
    'inferred': inferred,
    'degraded': degraded,
    'nextCursor': nextCursor,
  };
}

class SfmAskSource extends _Value {
  const SfmAskSource({
    required this.number,
    required this.nodeId,
    required this.chunkId,
    required this.fileName,
    this.title,
    required this.kind,
    required this.text,
    required this.locator,
  });

  final int number;
  final String nodeId;
  final String chunkId;
  final String fileName;
  final String? title;
  final SfmMatchKind kind;
  final String text;
  final SfmLocator locator;

  @override
  Map<String, Object?> get _fields => {
    'number': number,
    'nodeId': nodeId,
    'chunkId': chunkId,
    'fileName': fileName,
    'title': title,
    'kind': kind,
    'text': text,
    'locator': locator,
  };
}

enum SfmAskOutcome { answered, noSources }

class SfmAskDone extends _Value {
  const SfmAskDone({
    required this.outcome,
    required this.inputTokens,
    required this.outputTokens,
    required this.degraded,
    required this.citations,
  });

  final SfmAskOutcome outcome;
  final int inputTokens;
  final int outputTokens;
  final List<SfmDegraded> degraded;

  /// Ascending, without repeats.
  final List<int> citations;

  @override
  Map<String, Object?> get _fields => {
    'outcome': outcome,
    'inputTokens': inputTokens,
    'outputTokens': outputTokens,
    'degraded': degraded,
    'citations': citations,
  };
}

// --- Index and queue (P06, P02 part B) ---

enum SfmIndexState { ready, reindexing, backfilling, unavailable }

class SfmIndexTarget extends _Value {
  const SfmIndexTarget({
    required this.id,
    required this.state,
    this.embedModel,
    required this.dimension,
    required this.quantization,
    required this.coverage,
    required this.points,
    required this.densePoints,
    required this.cursorLag,
    required this.filled,
    required this.denseBlocked,
    required this.createdAt,
    this.activatedAt,
  });

  final String id;

  /// building | active | retiring.
  final String state;
  final String? embedModel;
  final int dimension;
  final String quantization;
  final double coverage;
  final int points;
  final int densePoints;
  final int cursorLag;
  final bool filled;
  final bool denseBlocked;
  final DateTime createdAt;
  final DateTime? activatedAt;

  @override
  Map<String, Object?> get _fields => {
    'id': id,
    'state': state,
    'embedModel': embedModel,
    'dimension': dimension,
    'quantization': quantization,
    'coverage': coverage,
    'points': points,
    'densePoints': densePoints,
    'cursorLag': cursorLag,
    'filled': filled,
    'denseBlocked': denseBlocked,
    'createdAt': createdAt,
    'activatedAt': activatedAt,
  };
}

class SfmIndexEstimate extends _Value {
  const SfmIndexEstimate({required this.points, required this.tokens, required this.calls});

  final int points;
  final int tokens;
  final int calls;

  @override
  Map<String, Object?> get _fields => {'points': points, 'tokens': tokens, 'calls': calls};
}

class SfmIndexStatus extends _Value {
  const SfmIndexStatus({
    required this.state,
    required this.coverage,
    this.reindexRequired,
    required this.targets,
    required this.estimate,
  });

  final SfmIndexState state;
  final double coverage;

  /// embed_model_changed | canary_mismatch | collections_missing.
  final String? reindexRequired;
  final List<SfmIndexTarget> targets;
  final SfmIndexEstimate estimate;

  @override
  Map<String, Object?> get _fields => {
    'state': state,
    'coverage': coverage,
    'reindexRequired': reindexRequired,
    'targets': targets,
    'estimate': estimate,
  };
}

class SfmQueueKind extends _Value {
  const SfmQueueKind({
    required this.kind,
    required this.queued,
    required this.running,
    required this.parked,
    required this.failed,
    required this.done,
    required this.oldestQueued,
  });

  final String kind;
  final int queued;
  final int running;
  final int parked;
  final int failed;
  final int done;
  final Duration oldestQueued;

  @override
  Map<String, Object?> get _fields => {
    'kind': kind,
    'queued': queued,
    'running': running,
    'parked': parked,
    'failed': failed,
    'done': done,
    'oldestQueued': oldestQueued,
  };
}

class SfmQueueStats extends _Value {
  const SfmQueueStats({required this.kinds, required this.parked, required this.oldestQueued});

  final List<SfmQueueKind> kinds;

  /// Jobs waiting, by reason.
  final Map<String, int> parked;
  final Duration oldestQueued;

  @override
  Map<String, Object?> get _fields => {
    'kinds': kinds,
    'parked': parked,
    'oldestQueued': oldestQueued,
  };
}
