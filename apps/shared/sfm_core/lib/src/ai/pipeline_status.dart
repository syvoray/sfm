// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';

import '../../providers.dart';
import '../ai_mapping.dart';
import '../ai_models.dart';
import '../models.dart';

/// Node id → the latest pipeline.progress seen since the app started (spec §10: progress without
/// reloading the lists). Another server starts it over.
class PipelineStatusStore extends Notifier<Map<String, SfmPipeline>> {
  @override
  Map<String, SfmPipeline> build() {
    ref
      ..watch(serverConnectionProvider.select((s) => s.value?.current?.id))
      ..listen(eventStreamProvider, (_, next) {
        if (next case AsyncData(:final value) when value.type == 'pipeline.progress') {
          final nodeId = value.data['node_id'];
          if (nodeId is! String) {
            return;
          }
          final SfmPipeline pipeline;
          try {
            pipeline = pipelineFromEvent(value.data);
          } on Object {
            return; // an event this app cannot read changes nothing
          }
          state = {...state, nodeId: pipeline};
        }
      });
    return const {};
  }
}

/// The live pipeline when it is for the file's current version and not older than the file's own,
/// else the file's own: a pipeline.progress missed while the stream was down, or a stage the
/// server changed without an event, leaves the live one behind what the listing reads.
SfmPipeline? latestPipeline(Map<String, SfmPipeline> live, SfmFile file) {
  final pipeline = live[file.id];
  if (pipeline == null || pipeline.versionId != file.versionId) {
    return file.pipeline;
  }
  final own = _lastChange(file.pipeline);
  final seen = _lastChange(pipeline);
  return own != null && (seen == null || own.isAfter(seen)) ? file.pipeline : pipeline;
}

/// When a stage of [pipeline] last changed; null without stages.
DateTime? _lastChange(SfmPipeline? pipeline) {
  DateTime? last;
  for (final stage in pipeline?.stages.values ?? const <SfmPipelineStage>[]) {
    if (last == null || stage.updatedAt.isAfter(last)) {
      last = stage.updatedAt;
    }
  }
  return last;
}

enum SfmPipelinePhase { analyzing, ready, waitingModel, noModel, waitingBudget, failed }

class SfmPipelineSummary {
  const SfmPipelineSummary(this.phase, {this.role, this.stage, this.reason});

  final SfmPipelinePhase phase;

  /// For waitingModel, noModel and waitingBudget, from `model:<role>`, `nomodel:<role>` and
  /// `budget:<role>`.
  final SfmAiRole? role;

  /// The stage the phase comes from.
  final String? stage;

  /// That stage's raw reason.
  final String? reason;

  @override
  bool operator ==(Object other) =>
      other is SfmPipelineSummary &&
      other.phase == phase &&
      other.role == role &&
      other.stage == stage &&
      other.reason == reason;

  @override
  int get hashCode => Object.hash(phase, role, stage, reason);

  @override
  String toString() => 'SfmPipelineSummary($phase, role: $role, stage: $stage, reason: $reason)';
}

/// The stage states a partial pipeline is explained by, in the order they win.
const _waits = [
  ('waiting_model', SfmPipelinePhase.waitingModel, 'model:'),
  ('no_model', SfmPipelinePhase.noModel, 'nomodel:'),
  ('waiting_budget', SfmPipelinePhase.waitingBudget, 'budget:'),
  ('failed', SfmPipelinePhase.failed, null),
];

/// processing → analyzing; ready → ready; partial → the first stage, by stage name, in
/// waiting_model, else in no_model, else in waiting_budget, else in failed; a partial without any
/// of them → failed. Null pipeline or unknown status → null.
SfmPipelineSummary? summarizePipeline(SfmPipeline? pipeline) {
  switch (pipeline?.status) {
    case null:
      return null;
    case SfmPipelineStatus.processing:
      return const SfmPipelineSummary(SfmPipelinePhase.analyzing);
    case SfmPipelineStatus.ready:
      return const SfmPipelineSummary(SfmPipelinePhase.ready);
    case SfmPipelineStatus.partial:
      final stages = pipeline!.stages;
      final names = stages.keys.toList()..sort();
      for (final (state, phase, prefix) in _waits) {
        for (final name in names) {
          final stage = stages[name]!;
          if (stage.state != state) {
            continue;
          }
          final reason = stage.reason;
          final role = prefix != null && reason != null && reason.startsWith(prefix)
              ? SfmAiRole.values.asNameMap()[reason.substring(prefix.length)]
              : null;
          return SfmPipelineSummary(phase, role: role, stage: name, reason: reason);
        }
      }
      return const SfmPipelineSummary(SfmPipelinePhase.failed);
  }
}
