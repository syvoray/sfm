// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:dio/dio.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:sfm_api/sfm_api.dart';

import '../../providers.dart';
import '../ai_mapping.dart';
import '../ai_models.dart';
import '../value.dart';

enum AskPhase { idle, searching, answering, done, failed, canceled }

/// Where a question stands: its sources, the answer so far and how it ended.
class AskState {
  const AskState({
    this.phase = AskPhase.idle,
    this.question = '',
    this.sources = const [],
    this.answer = '',
    this.citations = const {},
    this.degraded = const [],
    this.outcome,
    this.error,
  });

  final AskPhase phase;
  final String question;
  final List<SfmAskSource> sources;

  /// The deltas so far, joined.
  final String answer;

  /// Empty until done: only these numbers become links (contract §4.12).
  final Set<int> citations;
  final List<SfmDegraded> degraded;
  final SfmAskOutcome? outcome;

  /// The problem before the stream, the error event, or the broken stream.
  final SfmApiException? error;

  /// Searching or answering.
  bool get running => phase == AskPhase.searching || phase == AskPhase.answering;

  /// Failed or canceled with some answer text.
  bool get incomplete =>
      (phase == AskPhase.failed || phase == AskPhase.canceled) && answer.isNotEmpty;

  AskState _with({
    AskPhase? phase,
    List<SfmAskSource>? sources,
    String? answer,
    Set<int>? citations,
    List<SfmDegraded>? degraded,
    SfmAskOutcome? outcome,
    SfmApiException? error,
  }) => AskState(
    phase: phase ?? this.phase,
    question: question,
    sources: sources ?? this.sources,
    answer: answer ?? this.answer,
    citations: citations ?? this.citations,
    degraded: degraded ?? this.degraded,
    outcome: outcome ?? this.outcome,
    error: error ?? this.error,
  );

  Map<String, Object?> get _fields => {
    'phase': phase,
    'question': question,
    'sources': sources,
    'answer': answer,
    'citations': citations,
    'degraded': degraded,
    'outcome': outcome,
    'error': error?.toString(),
  };

  @override
  bool operator ==(Object other) => other is AskState && fieldsEqual(other._fields, _fields);

  @override
  int get hashCode => fieldsHash(_fields);

  @override
  String toString() => describe('AskState', _fields);
}

/// One question at a time, streamed: searching → answering (on sources) → done | failed, or
/// canceled.
class AskController extends Notifier<AskState> {
  CancelToken? _cancel;
  int _question = 0; // which question the stream being read belongs to

  @override
  AskState build() {
    ref.onDispose(() => _cancel?.cancel()); // leaving the screen stops the question
    return const AskState();
  }

  /// Trims the question; a blank one does nothing. Cancels a question still running, then
  /// searching → answering (on sources) → done | failed. A new ask() while one runs cancels the
  /// old one first.
  Future<void> ask(String question, {SfmSearchFilters? filters}) async {
    final text = question.trim();
    if (text.isEmpty) {
      return;
    }
    await cancel();
    final api = ref.read(apiProvider);
    if (api == null) {
      throw StateError('no current server');
    }
    final token = _cancel = CancelToken();
    final id = ++_question;
    bool current() => id == _question && ref.mounted;
    state = AskState(phase: AskPhase.searching, question: text);
    try {
      final events = await api.ask.ask(
        ApiAskRequest(
          question: text,
          filters: filters == null || filters.isEmpty ? null : filtersToApi(filters),
        ),
        cancel: token,
      );
      await for (final event in events) {
        if (!current()) {
          return;
        }
        state = switch (event) {
          AskSources(:final sources) => state._with(
            phase: AskPhase.answering,
            sources: [for (final s in sources) askSourceFromApi(s)],
          ),
          AskDelta(:final text) => state._with(answer: state.answer + text),
          AskDone(:final done) => _done(askDoneFromApi(done)),
          AskError(:final problem) => state._with(phase: AskPhase.failed, error: problem),
        };
      }
    } on SfmApiException catch (e) {
      if (current()) {
        state = token.isCancelled
            ? state._with(phase: AskPhase.canceled)
            : state._with(phase: AskPhase.failed, error: e);
      }
    }
  }

  AskState _done(SfmAskDone done) => state._with(
    phase: AskPhase.done,
    citations: done.citations.toSet(),
    degraded: done.degraded,
    outcome: done.outcome,
  );

  /// Closes the request; the state becomes canceled and keeps what arrived.
  Future<void> cancel() async {
    final token = _cancel;
    _cancel = null;
    if (token == null || token.isCancelled) {
      return;
    }
    token.cancel();
    if (state.running) {
      state = state._with(phase: AskPhase.canceled);
    }
  }

  /// Back to idle (cancels first).
  void clear() {
    final token = _cancel;
    _cancel = null;
    token?.cancel();
    _question++;
    state = const AskState();
  }
}
