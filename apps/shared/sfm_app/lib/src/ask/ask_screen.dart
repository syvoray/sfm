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

import '../ai/file_location.dart';
import '../ai/labels.dart';
import '../l10n/sfm_localizations.dart';
import '../screens/error_messages.dart';
import '../search/hit_tile.dart';
import '../search/search_screen.dart';
import '../widgets/system_back.dart';

/// The message for an Ask problem code (before the stream or in the error event), else
/// messageForError.
String askProblemText(SfmLocalizations l10n, Object error) => switch (error) {
  SfmApiException(code: 'ask_in_progress') => l10n.askInProgress,
  SfmApiException(code: 'chat_not_configured') => l10n.askChatNotConfigured,
  SfmApiException(code: 'chat_unavailable') => l10n.askChatUnavailable,
  SfmApiException(code: 'chat_context_too_small') => l10n.askContextTooSmall,
  SfmApiException(code: 'chat_failed') => l10n.askChatFailed,
  SfmApiException(code: 'chat_empty_answer') => l10n.askEmptyAnswer,
  SfmApiException(code: 'question_too_long') => l10n.askQuestionTooLong,
  SfmApiException(code: 'index_unavailable' || 'search_degraded') => searchErrorText(l10n, error),
  _ => messageForError(l10n, error),
};

/// `/ask?q=<question>`: asks at once when q is not blank. The question field (Key('ask.field')),
/// Ask (Key('ask.submit')) or Stop (Key('ask.cancel')) while running, the answer, the numbered
/// sources (`Key('ask.source.<number>')`), the degraded notices and the outcome.
class AskScreen extends ConsumerStatefulWidget {
  const AskScreen({super.key, required this.question});

  final String question;

  @override
  ConsumerState<AskScreen> createState() => _AskScreenState();
}

class _AskScreenState extends ConsumerState<AskScreen> {
  late final _field = TextEditingController(text: widget.question);

  @override
  void initState() {
    super.initState();
    // The route's q only seeds the first question (a blank one asks nothing: the controller
    // ignores it); after this frame, as providers do not change while the tree builds.
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (mounted) {
        unawaited(_ask());
      }
    });
  }

  @override
  void dispose() {
    _field.dispose();
    super.dispose();
  }

  Future<void> _ask() => ref.read(askControllerProvider.notifier).ask(_field.text);

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final theme = Theme.of(context);
    final locale = Localizations.localeOf(context).toLanguageTag();
    final state = ref.watch(askControllerProvider);
    final muted = theme.textTheme.bodyMedium?.copyWith(color: theme.colorScheme.onSurfaceVariant);
    final ended = switch (state.phase) {
      AskPhase.done || AskPhase.failed || AskPhase.canceled => true,
      _ => false,
    };
    final error = state.error;
    SfmAskSource? source(int number) => state.sources.where((s) => s.number == number).firstOrNull;
    return SystemBack(
      onBack: () => context.go('/home'),
      child: Scaffold(
        appBar: AppBar(title: Text(l10n.askTitle)),
        body: ListView(
          padding: const EdgeInsets.all(SfmTokens.space4),
          children: [
            TextField(
              key: const Key('ask.field'),
              controller: _field,
              minLines: 1,
              maxLines: 4,
              decoration: InputDecoration(hintText: l10n.askHint),
            ),
            const SizedBox(height: SfmTokens.space2),
            Align(
              alignment: AlignmentDirectional.centerEnd,
              child: state.running
                  ? FilledButton.tonalIcon(
                      key: const Key('ask.cancel'),
                      onPressed: () => unawaited(ref.read(askControllerProvider.notifier).cancel()),
                      icon: const Icon(Icons.stop),
                      label: Text(l10n.askStop),
                    )
                  : FilledButton.icon(
                      key: const Key('ask.submit'),
                      onPressed: () => unawaited(_ask()),
                      icon: const Icon(Icons.question_answer_outlined),
                      label: Text(l10n.askSubmit),
                    ),
            ),
            const SizedBox(height: SfmTokens.space4),
            if (state.phase == AskPhase.searching)
              Row(
                spacing: SfmTokens.space2,
                children: [
                  Icon(Icons.manage_search, color: theme.colorScheme.onSurfaceVariant),
                  Expanded(child: Text(l10n.askSearching, style: muted)),
                ],
              ),
            if (state.phase == AskPhase.failed && state.answer.isEmpty && error != null)
              SfmBanner(
                message: askProblemText(l10n, error),
                tone: SfmTone.danger,
                icon: Icons.error_outline,
              ),
            if (state.answer.isNotEmpty || state.phase == AskPhase.answering)
              SfmStreamedText(
                text: state.answer,
                streaming: state.phase == AskPhase.answering,
                citations: state.citations,
                citationBuilder: (context, number) {
                  final cited = source(number);
                  return SfmCitationChip(
                    number: number,
                    tooltip: cited == null
                        ? '[$number]'
                        : l10n.askCitationTooltip(
                            cited.fileName,
                            locatorText(l10n, cited.kind, cited.locator),
                          ),
                    onPressed: cited == null
                        ? null
                        : () => context.go(fileLocation(cited.nodeId, locator: cited.locator)),
                  );
                },
              ),
            if (ended) ...[
              for (final degraded in state.degraded)
                Padding(
                  padding: const EdgeInsets.only(top: SfmTokens.space2),
                  child: SfmBanner(
                    key: Key('ask.degraded.${degraded.code.name}'),
                    message: degradedText(l10n, degraded, locale),
                    tone: SfmTone.warning,
                    icon: Icons.info_outline,
                  ),
                ),
              if (state.outcome == SfmAskOutcome.noSources)
                Text(l10n.askNoSources, style: muted)
              else if (state.phase == AskPhase.failed && state.answer.isNotEmpty && error != null)
                Text(l10n.askIncomplete(askProblemText(l10n, error)), style: muted)
              else if (state.phase == AskPhase.canceled)
                Text(l10n.askCanceled, style: muted),
            ],
            if (state.sources.isNotEmpty)
              ExpansionTile(
                initiallyExpanded: true,
                tilePadding: EdgeInsets.zero,
                title: Text(l10n.askSources),
                children: [
                  for (final s in state.sources)
                    ListTile(
                      key: Key('ask.source.${s.number}'),
                      contentPadding: EdgeInsets.zero,
                      leading: Text('[${s.number}]', style: theme.textTheme.labelLarge),
                      title: Text(s.fileName),
                      subtitle: Column(
                        crossAxisAlignment: CrossAxisAlignment.start,
                        children: [
                          Row(
                            spacing: SfmTokens.space1,
                            children: [
                              Icon(matchIcon(s.kind), size: 16),
                              Text(locatorText(l10n, s.kind, s.locator)),
                            ],
                          ),
                          Text(s.text, maxLines: 3, overflow: TextOverflow.ellipsis),
                        ],
                      ),
                      onTap: () => context.go(fileLocation(s.nodeId, locator: s.locator)),
                    ),
                ],
              ),
          ],
        ),
      ),
    );
  }
}
