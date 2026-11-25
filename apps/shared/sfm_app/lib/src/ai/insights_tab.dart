// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../l10n/sfm_localizations.dart';
import '../providers.dart';
import '../screens/error_messages.dart';
import '../screens/file/tag_editor.dart';
import 'analysis_fields.dart';
import 'file_badges.dart';
import 'file_location.dart';
import 'labels.dart';
import 'similar_files.dart';

/// A file as the insights show it: a new version, or a step of its analysis, reads the transcript
/// and the extracted text again (P08's shell reloads the file on pipeline.progress).
typedef _FileState = (String id, String versionId, SfmPipeline? pipeline);

final _transcriptProvider = FutureProvider.autoDispose.family<SfmTranscript?, _FileState>(
  (ref, file) => ref.watch(analysisRepositoryProvider).transcript(file.$1),
);

final _textProvider = FutureProvider.autoDispose.family<SfmExtractedText?, _FileState>(
  (ref, file) => ref.watch(analysisRepositoryProvider).text(file.$1),
);

/// The insights tab (id "insights"): state and reanalysis, the analysis with corrections, the
/// suggested name, tags, the transcript or the extracted text, and similar files.
class InsightsTab extends ConsumerWidget {
  const InsightsTab({super.key, required this.file});

  final SfmFile file;

  /// From this width the analysis and the rest (tags, transcript or text, similar files) stand
  /// side by side, so that both start in sight.
  static const double _twoColumns = 720;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = SfmLocalizations.of(context);
    final analysis = file.analysis;
    final search = ref.watch(serverInfoProvider).value?.features.contains('search') ?? false;
    final kind = file.mediaKind;
    final suggested = analysis?.suggestedName ?? '';
    final details = [
      if (analysis == null)
        SfmEmptyState(icon: Icons.auto_awesome_outlined, title: l10n.insightsNotAnalyzed)
      else
        _Analysis(file: file, analysis: analysis),
    ];
    final more = [
      _Heading(l10n.detailsTags),
      TagEditor(file: file),
      if (kind == SfmMediaKind.audio || kind == SfmMediaKind.video) _Transcript(file: file),
      if (kind == SfmMediaKind.document) _ExtractedText(file: file),
      if (search) ...[const SizedBox(height: SfmTokens.space6), SimilarFiles(fileId: file.id)],
    ];
    Widget column(List<Widget> children) =>
        Column(crossAxisAlignment: CrossAxisAlignment.stretch, children: children);
    // A column and not a lazy list: everything is built, so finding a part of the tab (and
    // scrolling to it) does not depend on how far down it is.
    return LayoutBuilder(
      builder: (context, constraints) => SingleChildScrollView(
        padding: const EdgeInsets.all(SfmTokens.space4),
        child: column([
          Row(
            children: [
              PipelineStateBadge(file: file, showReady: true),
              const Spacer(),
              _ReanalyzeMenu(fileId: file.id),
            ],
          ),
          // A decision waiting for the user comes first, in sight.
          if (suggested.isNotEmpty && suggested != file.name) ...[
            const SizedBox(height: SfmTokens.space2),
            _SuggestedName(file: file, name: suggested),
          ],
          if (constraints.maxWidth >= _twoColumns)
            Row(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Expanded(child: column(details)),
                const SizedBox(width: SfmTokens.space6),
                Expanded(child: column(more)),
              ],
            )
          else ...[
            ...details,
            ...more,
          ],
        ]),
      ),
    );
  }
}

class _Heading extends StatelessWidget {
  const _Heading(this.text);

  final String text;

  @override
  Widget build(BuildContext context) => Padding(
    padding: const EdgeInsets.only(top: SfmTokens.space6, bottom: SfmTokens.space2),
    child: Text(text, style: Theme.of(context).textTheme.titleSmall),
  );
}

String _errorText(SfmLocalizations l10n, Object error) => switch (error) {
  SfmApiException(code: 'unknown_category') => l10n.errorUnknownCategory,
  SfmApiException(code: 'field_too_long') => l10n.errorFieldTooLong,
  _ => messageForError(l10n, error),
};

/// Sends a correction and reloads the file. A refusal shows in a SnackBar and goes on to the
/// caller, so that a field being corrected stays open.
Future<void> _correct(
  BuildContext context,
  WidgetRef ref,
  String fileId,
  SfmAnalysisCorrection correction,
) async {
  final l10n = SfmLocalizations.of(context);
  final messenger = ScaffoldMessenger.of(context);
  try {
    await ref.read(analysisRepositoryProvider).correct(fileId, correction);
    ref.invalidate(fileProvider(fileId));
  } on Exception catch (e) {
    messenger.showSnackBar(SnackBar(content: Text(_errorText(l10n, e))));
    rethrow;
  }
}

class _ReanalyzeMenu extends ConsumerWidget {
  const _ReanalyzeMenu({required this.fileId});

  final String fileId;

  Future<void> _reanalyze(BuildContext context, WidgetRef ref, bool everything) async {
    final l10n = SfmLocalizations.of(context);
    final messenger = ScaffoldMessenger.of(context);
    final repository = ref.read(analysisRepositoryProvider);
    if (everything) {
      final go = await showDialog<bool>(
        context: context,
        builder: (context) => AlertDialog(
          title: Text(l10n.insightsReanalyzeAll),
          content: Text(l10n.insightsReanalyzeAllConfirm),
          actions: [
            TextButton(
              onPressed: () => Navigator.of(context).pop(false),
              child: Text(l10n.actionCancel),
            ),
            FilledButton(
              onPressed: () => Navigator.of(context).pop(true),
              child: Text(l10n.actionContinue),
            ),
          ],
        ),
      );
      if (go != true) {
        return;
      }
    }
    try {
      await repository.reanalyze(fileId, everything: everything);
      messenger.showSnackBar(SnackBar(content: Text(l10n.insightsReanalyzeStarted)));
    } on Exception catch (e) {
      messenger.showSnackBar(SnackBar(content: Text(messageForError(l10n, e))));
    }
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = SfmLocalizations.of(context);
    return PopupMenuButton<bool>(
      key: const Key('insights.reanalyze'),
      icon: const Icon(Icons.refresh),
      onSelected: (everything) => unawaited(_reanalyze(context, ref, everything)),
      itemBuilder: (context) => [
        PopupMenuItem(value: false, child: Text(l10n.insightsReanalyze)),
        PopupMenuItem(value: true, child: Text(l10n.insightsReanalyzeAll)),
      ],
    );
  }
}

class _Analysis extends ConsumerWidget {
  const _Analysis({required this.file, required this.analysis});

  final SfmFile file;
  final SfmAnalysis analysis;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = SfmLocalizations.of(context);
    final theme = Theme.of(context);
    final locale = Localizations.localeOf(context).toLanguageTag();
    final muted = theme.textTheme.labelMedium?.copyWith(color: theme.colorScheme.onSurfaceVariant);
    Future<void> correct(SfmAnalysisCorrection correction) =>
        _correct(context, ref, file.id, correction);
    Widget field(
      String name,
      String label,
      String value,
      SfmAnalysisCorrection Function(String) to, {
      required int maxLength,
      int maxLines = 1,
    }) => CorrectableField(
      field: name,
      label: label,
      value: value,
      edited: analysis.userFields.contains(name),
      maxLines: maxLines,
      maxLength: maxLength,
      onSave: (value) => correct(to(value)),
    );
    Widget fact(String label, Widget value) => Padding(
      padding: const EdgeInsets.symmetric(vertical: SfmTokens.space2),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        spacing: SfmTokens.space1,
        children: [
          Text(label, style: theme.textTheme.labelMedium),
          value,
        ],
      ),
    );
    final taxonomy = ref.watch(taxonomyProvider).value ?? const [];
    final keys = [
      for (final c in taxonomy) c.key,
      if (!taxonomy.any((c) => c.key == analysis.category)) analysis.category,
    ];
    final entities = analysis.entities;
    String money(SfmAmount amount) =>
        NumberFormat.simpleCurrency(locale: locale, name: amount.currency).format(amount.value);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        const SizedBox(height: SfmTokens.space2),
        // The longest corrections the server keeps (P05): 200, 4000 and 80 characters.
        field(
          'title',
          l10n.insightsTitle,
          analysis.title,
          (v) => SfmAnalysisCorrection(title: v),
          maxLength: 200,
        ),
        field(
          'summary',
          l10n.insightsSummary,
          analysis.summary,
          (v) => SfmAnalysisCorrection(summary: v),
          maxLines: 8,
          maxLength: 4000,
        ),
        field(
          'doc_type',
          l10n.insightsDocType,
          analysis.docType,
          (v) => SfmAnalysisCorrection(docType: v),
          maxLength: 80,
        ),
        const SizedBox(height: SfmTokens.space2),
        DropdownMenu<String>(
          key: const Key('insights.category'),
          // Full width, which also keeps DropdownMenu from building every entry to measure
          // itself (they would all be found in the tab).
          expandedInsets: EdgeInsets.zero,
          initialSelection: analysis.category,
          label: Text(l10n.insightsCategory),
          dropdownMenuEntries: [
            for (final key in keys)
              DropdownMenuEntry(value: key, label: categoryLabel(l10n, key, taxonomy)),
          ],
          onSelected: (key) {
            if (key != null && key != analysis.category) {
              // A refusal is already in the SnackBar.
              unawaited(correct(SfmAnalysisCorrection(category: key)).catchError((Object _) {}));
            }
          },
        ),
        fact(l10n.insightsLanguage, Text(analysis.language)),
        if (analysis.sensitivity != SfmSensitivity.none)
          fact(
            l10n.insightsSensitivity,
            Align(
              alignment: AlignmentDirectional.centerStart,
              child: SfmStatusBadge(
                label: sensitivityText(l10n, analysis.sensitivity),
                tone: SfmTone.warning,
                icon: Icons.privacy_tip_outlined,
              ),
            ),
          ),
        for (final (label, names) in [
          (l10n.insightsPeople, entities.people),
          (l10n.insightsOrganizations, entities.organizations),
          (l10n.insightsPlaces, entities.places),
          (l10n.insightsProducts, entities.products),
        ])
          if (names.isNotEmpty)
            fact(
              label,
              Wrap(
                spacing: SfmTokens.space2,
                runSpacing: SfmTokens.space2,
                children: [for (final name in names) SfmChip(label: name)],
              ),
            ),
        if (analysis.keyDates.isNotEmpty)
          fact(
            l10n.insightsKeyDates,
            Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                for (final d in analysis.keyDates)
                  Text('${DateFormat.yMMMd(locale).format(d.date)} · ${d.label}'),
              ],
            ),
          ),
        if (analysis.amounts.isNotEmpty)
          fact(
            l10n.insightsAmounts,
            Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [for (final a in analysis.amounts) Text('${money(a)} · ${a.label}')],
            ),
          ),
        Text(l10n.insightsByModel(analysis.model), style: muted),
      ],
    );
  }
}

class _SuggestedName extends ConsumerWidget {
  const _SuggestedName({required this.file, required this.name});

  final SfmFile file;
  final String name;

  Future<void> _decide(BuildContext context, WidgetRef ref, {required bool accept}) async {
    final l10n = SfmLocalizations.of(context);
    final messenger = ScaffoldMessenger.of(context);
    final repository = ref.read(analysisRepositoryProvider);
    try {
      if (accept) {
        await repository.acceptSuggestedName(file);
        // The new name shows in every list too.
        ref
          ..invalidate(childrenProvider)
          ..invalidate(filesListProvider)
          ..invalidate(nodeProvider);
      } else {
        await repository.dismissSuggestedName(file.id);
      }
      ref.invalidate(fileProvider(file.id));
    } on Exception catch (e) {
      messenger.showSnackBar(SnackBar(content: Text(messageForError(l10n, e))));
    }
  }

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = SfmLocalizations.of(context);
    final (background, foreground) = toneColors(context, SfmTone.ai);
    return Card(
      key: const Key('insights.suggested'),
      color: background,
      child: Padding(
        padding: const EdgeInsets.all(SfmTokens.space4),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          spacing: SfmTokens.space2,
          children: [
            Row(
              spacing: SfmTokens.space2,
              children: [
                Icon(Icons.drive_file_rename_outline, color: foreground),
                Text(
                  l10n.suggestedNameTitle,
                  style: Theme.of(context).textTheme.titleSmall?.copyWith(color: foreground),
                ),
              ],
            ),
            SelectableText(name, style: TextStyle(color: foreground)),
            Wrap(
              alignment: WrapAlignment.end,
              spacing: SfmTokens.space2,
              children: [
                TextButton(
                  key: const Key('insights.suggested.dismiss'),
                  onPressed: () => unawaited(_decide(context, ref, accept: false)),
                  child: Text(l10n.suggestedNameDismiss),
                ),
                FilledButton(
                  key: const Key('insights.suggested.accept'),
                  onPressed: () => unawaited(_decide(context, ref, accept: true)),
                  child: Text(l10n.suggestedNameAccept),
                ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}

/// The transcript, one line per segment (`Key('insights.transcript.<n>')`), each opening the
/// player at its start.
class _Transcript extends ConsumerWidget {
  const _Transcript({required this.file});

  final SfmFile file;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final transcript = ref
        .watch(_transcriptProvider((file.id, file.versionId, file.pipeline)))
        .value;
    if (transcript == null || transcript.segments.isEmpty) {
      return const SizedBox.shrink();
    }
    final theme = Theme.of(context);
    final time = theme.textTheme.labelLarge?.copyWith(
      color: theme.colorScheme.primary,
      fontFeatures: const [FontFeature.tabularFigures()],
    );
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        _Heading(SfmLocalizations.of(context).insightsTranscript),
        for (final (i, segment) in transcript.segments.indexed)
          InkWell(
            key: Key('insights.transcript.$i'),
            borderRadius: BorderRadius.circular(SfmTokens.radiusSmall),
            onTap: () =>
                context.go(fileLocation(file.id, locator: SfmLocator(start: segment.start))),
            child: Padding(
              padding: const EdgeInsets.symmetric(
                vertical: SfmTokens.space1 + 2,
                horizontal: SfmTokens.space1,
              ),
              child: Row(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  SizedBox(width: 72, child: Text(formatPosition(segment.start), style: time)),
                  Expanded(child: Text(segment.text)),
                ],
              ),
            ),
          ),
      ],
    );
  }
}

/// The extracted text, shown on request, a header per page (`Key('insights.page.<n>')`) that
/// opens the document at that page.
class _ExtractedText extends ConsumerStatefulWidget {
  const _ExtractedText({required this.file});

  final SfmFile file;

  @override
  ConsumerState<_ExtractedText> createState() => _ExtractedTextState();
}

class _ExtractedTextState extends ConsumerState<_ExtractedText> {
  bool _shown = false;

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final file = widget.file;
    if (!_shown) {
      return Padding(
        padding: const EdgeInsets.only(top: SfmTokens.space4),
        child: Align(
          alignment: AlignmentDirectional.centerStart,
          child: TextButton.icon(
            key: const Key('insights.showText'),
            onPressed: () => setState(() => _shown = true),
            icon: const Icon(Icons.article_outlined),
            label: Text(l10n.insightsShowText),
          ),
        ),
      );
    }
    final text = ref.watch(_textProvider((file.id, file.versionId, file.pipeline))).value;
    if (text == null) {
      return const SizedBox.shrink();
    }
    final theme = Theme.of(context);
    final muted = theme.textTheme.bodyMedium?.copyWith(color: theme.colorScheme.onSurfaceVariant);
    return Column(
      crossAxisAlignment: CrossAxisAlignment.stretch,
      children: [
        _Heading(l10n.insightsExtractedText),
        for (final page in text.pages) ...[
          InkWell(
            key: Key('insights.page.${page.page}'),
            borderRadius: BorderRadius.circular(SfmTokens.radiusSmall),
            onTap: () => context.go(fileLocation(file.id, locator: SfmLocator(page: page.page))),
            child: Padding(
              padding: const EdgeInsets.symmetric(vertical: SfmTokens.space2),
              child: Text(
                l10n.insightsPageHeader(page.page),
                style: theme.textTheme.labelLarge?.copyWith(color: theme.colorScheme.primary),
              ),
            ),
          ),
          if (page.needsVision)
            Text(l10n.insightsPageNeedsVision, style: muted)
          else
            SelectableText(page.text),
        ],
        if (text.truncated) ...[
          const SizedBox(height: SfmTokens.space2),
          Text(l10n.insightsTextTruncated, style: muted),
        ],
      ],
    );
  }
}
