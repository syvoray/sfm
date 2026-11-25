// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:intl/intl.dart';
import 'package:sfm_core/sfm_core.dart';

import '../l10n/sfm_localizations.dart';

// Every AI word on screen comes from here.

/// The 13 keys of the server's default taxonomy have words of their own; other keys use the
/// taxonomy's label, and a key the taxonomy does not have shows as it is.
String categoryLabel(SfmLocalizations l10n, String key, List<SfmTaxonomyCategory> taxonomy) =>
    switch (key) {
      'finance' => l10n.categoryFinance,
      'legal' => l10n.categoryLegal,
      'identity' => l10n.categoryIdentity,
      'work' => l10n.categoryWork,
      'education' => l10n.categoryEducation,
      'health' => l10n.categoryHealth,
      'home' => l10n.categoryHome,
      'travel' => l10n.categoryTravel,
      'personal' => l10n.categoryPersonal,
      'media' => l10n.categoryMedia,
      'tech' => l10n.categoryTech,
      'reference' => l10n.categoryReference,
      'other' => l10n.categoryOther,
      _ => taxonomy.where((c) => c.key == key).firstOrNull?.label ?? key,
    };

/// What the role does, for anyone.
String roleTitle(SfmLocalizations l10n, SfmAiRole role) => switch (role) {
  SfmAiRole.chat => l10n.roleTitleChat,
  SfmAiRole.vision => l10n.roleTitleVision,
  SfmAiRole.asr => l10n.roleTitleAsr,
  SfmAiRole.embed => l10n.roleTitleEmbed,
  SfmAiRole.rerank => l10n.roleTitleRerank,
};

/// The role inside a sentence ("Waiting for the vision model").
String roleNoun(SfmLocalizations l10n, SfmAiRole role) => switch (role) {
  SfmAiRole.chat => l10n.roleNounChat,
  SfmAiRole.vision => l10n.roleNounVision,
  SfmAiRole.asr => l10n.roleNounAsr,
  SfmAiRole.embed => l10n.roleNounEmbed,
  SfmAiRole.rerank => l10n.roleNounRerank,
};

/// Why a role is unavailable (AiRoleStatus.reason).
String roleReasonText(SfmLocalizations l10n, String reason) => switch (reason) {
  'not_configured' => l10n.roleReasonNotConfigured,
  'connection_disabled' => l10n.roleReasonConnectionDisabled,
  'external_denied' => l10n.roleReasonExternalDenied,
  'needs_confirmation' => l10n.roleReasonNeedsConfirmation,
  'connection_down' => l10n.roleReasonConnectionDown,
  'model_missing' => l10n.roleReasonModelMissing,
  'model_failing' => l10n.roleReasonModelFailing,
  'probe_pending' => l10n.roleReasonProbePending,
  'probe_failed' => l10n.roleReasonProbeFailed,
  _ => l10n.roleReasonOther,
};

/// The state of a file's analysis; a wait without a known role reads as partial.
String pipelineText(SfmLocalizations l10n, SfmPipelineSummary summary) {
  final role = summary.role;
  return switch (summary.phase) {
    SfmPipelinePhase.analyzing => l10n.pipelineProcessing,
    SfmPipelinePhase.ready => l10n.pipelineReady,
    SfmPipelinePhase.waitingModel when role != null => l10n.pipelineWaitingModel(
      roleNoun(l10n, role),
    ),
    SfmPipelinePhase.noModel when role != null => l10n.pipelineNoModel(roleNoun(l10n, role)),
    SfmPipelinePhase.waitingBudget when role != null => l10n.pipelineWaitingBudget(
      roleNoun(l10n, role),
    ),
    _ => l10n.pipelinePartial,
  };
}

final _roleReason = RegExp(r'^(model|nomodel|budget):(\w+)$');

/// A stage's or a parked job's reason: `model:`, `nomodel:` and `budget:<role>` as pipelineText
/// says them, the reasons of P05 in words, anything else as its code.
String stageReasonText(SfmLocalizations l10n, String reason) {
  final match = _roleReason.firstMatch(reason);
  final role = match == null ? null : SfmAiRole.values.asNameMap()[match[2]];
  if (match != null && role != null) {
    final noun = roleNoun(l10n, role);
    return switch (match[1]) {
      'model' => l10n.pipelineWaitingModel(noun),
      'nomodel' => l10n.pipelineNoModel(noun),
      _ => l10n.pipelineWaitingBudget(noun),
    };
  }
  return switch (reason) {
    'unparseable' => l10n.stageReasonUnparseable,
    'too_large' => l10n.stageReasonTooLarge,
    'unsupported' => l10n.stageReasonUnsupported,
    'no_audio' => l10n.stageReasonNoAudio,
    'prompt_too_long' => l10n.stageReasonPromptTooLong,
    'invalid_output' => l10n.stageReasonInvalidOutput,
    'retry' => l10n.stageReasonRetry,
    'error' => l10n.stageReasonError,
    _ => l10n.stageReasonOther(reason),
  };
}

/// What a role sends to its provider, as the privacy notices list it (spec §9.7).
String dataKindText(SfmLocalizations l10n, SfmAiDataKind kind) => switch (kind) {
  SfmAiDataKind.fileText => l10n.sendsFileText,
  SfmAiDataKind.notes => l10n.sendsNotes,
  SfmAiDataKind.questionsWithPassages => l10n.sendsQuestionsWithPassages,
  SfmAiDataKind.images => l10n.sendsImages,
  SfmAiDataKind.videoFrames => l10n.sendsVideoFrames,
  SfmAiDataKind.audio => l10n.sendsAudio,
  SfmAiDataKind.passages => l10n.sendsPassages,
  SfmAiDataKind.queries => l10n.sendsQueries,
  SfmAiDataKind.candidatePassages => l10n.sendsCandidatePassages,
  SfmAiDataKind.other => l10n.sendsOther,
};

/// What kind of sensitive content the analysis found; none is not said.
String sensitivityText(SfmLocalizations l10n, SfmSensitivity sensitivity) => switch (sensitivity) {
  SfmSensitivity.none => '',
  SfmSensitivity.personal => l10n.sensitivityPersonal,
  SfmSensitivity.financial => l10n.sensitivityFinancial,
  SfmSensitivity.health => l10n.sensitivityHealth,
  SfmSensitivity.credentials => l10n.sensitivityCredentials,
};

/// Why a search or an answer is of lower quality than usual.
String degradedText(SfmLocalizations l10n, SfmDegraded degraded, String locale) =>
    switch (degraded.code) {
      SfmDegradedCode.rerankUnavailable => l10n.degradedRerank,
      SfmDegradedCode.embedUnavailable => l10n.degradedEmbed,
      SfmDegradedCode.reindexing => l10n.degradedReindexing,
      SfmDegradedCode.denseIncomplete => l10n.degradedDense(
        formatPercent(degraded.coverage ?? 0, locale),
      ),
      SfmDegradedCode.unknown => l10n.degradedOther,
    };

/// The origin badge's label: one provider by name, several by their count.
String originText(SfmLocalizations l10n, SfmAiOriginSummary origin) {
  final providers = origin.providers;
  final who = providers.length == 1 ? providers.single : l10n.aiOriginProviders(providers.length);
  return switch (origin.kind) {
    SfmAiOriginKind.off => l10n.aiOriginOff,
    SfmAiOriginKind.local => providers.isEmpty ? l10n.aiOriginLocal : l10n.aiOriginLocalWith(who),
    SfmAiOriginKind.external => l10n.aiOriginExternalWith(who),
    SfmAiOriginKind.mixed => l10n.aiOriginMixed,
  };
}

/// Where in the file a passage is: its note, the file's card, its page or its time; nothing
/// when the passage has no place.
String locatorText(SfmLocalizations l10n, SfmMatchKind kind, SfmLocator locator) {
  final page = locator.page;
  final start = locator.start;
  if (kind == SfmMatchKind.note || locator.noteId != null) {
    return l10n.locatorNote;
  }
  if (kind == SfmMatchKind.card) {
    return l10n.locatorCard;
  }
  if (page != null) {
    return l10n.locatorPage(page);
  }
  return start == null ? '' : formatPosition(start);
}

/// m:ss below an hour, h:mm:ss from there.
String formatPosition(Duration position) {
  final seconds = position.inSeconds;
  String two(int n) => n.toString().padLeft(2, '0');
  final (h, m, s) = (seconds ~/ 3600, seconds % 3600 ~/ 60, seconds % 60);
  return h > 0 ? '$h:${two(m)}:${two(s)}' : '$m:${two(s)}';
}

/// A fraction as a percentage of the locale, without decimals.
String formatPercent(double fraction, String locale) =>
    NumberFormat.percentPattern(locale).format(fraction);
