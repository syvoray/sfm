// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:intl/intl.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/sfm_api.dart' show SfmApiException;
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../ai/labels.dart';
import '../l10n/sfm_localizations.dart';
import '../screens/error_messages.dart';
import '../widgets/system_back.dart';
import 'hit_tile.dart';
import 'search_controller.dart';

/// index_unavailable, search_degraded (strict mode), search_unavailable and filters_invalid get
/// their own text; anything else messageForError.
String searchErrorText(SfmLocalizations l10n, Object error) => switch (error) {
  SfmApiException(code: 'index_unavailable') => l10n.searchIndexUnavailable,
  SfmApiException(code: 'search_degraded') => l10n.searchStrictDegraded,
  SfmApiException(code: 'search_unavailable') => l10n.searchNotConfigured,
  SfmApiException(code: 'filters_invalid') => l10n.searchFiltersInvalid,
  _ => messageForError(l10n, error),
};

/// A chip's words: kinds and the has-notes and folder filters translated, categories by the
/// taxonomy, dates in the locale, tags, MIME types and the language as they come.
String filterLabel(
  SfmLocalizations l10n,
  SfmSearchFilters filters,
  SfmFilterValue value,
  List<SfmTaxonomyCategory> taxonomy,
  String locale,
) {
  String day(DateTime d) => DateFormat.yMMMd(locale).format(d);
  final date = filters.date;
  return switch (value.field) {
    SfmFilterField.mediaKind => switch (SfmMediaKind.values.asNameMap()[value.value]) {
      SfmMediaKind.document => l10n.kindDocuments,
      SfmMediaKind.image => l10n.kindPhotos,
      SfmMediaKind.audio => l10n.kindAudio,
      SfmMediaKind.video => l10n.kindVideo,
      SfmMediaKind.archive => l10n.kindArchives,
      SfmMediaKind.code => l10n.kindCode,
      SfmMediaKind.data => l10n.kindData,
      SfmMediaKind.other || null => l10n.kindOther,
    },
    SfmFilterField.category => categoryLabel(l10n, value.value ?? '', taxonomy),
    SfmFilterField.tag || SfmFilterField.mime => value.value ?? '',
    SfmFilterField.language => filters.language ?? '',
    SfmFilterField.hasNotes => l10n.filterHasNotes,
    SfmFilterField.folder => l10n.filterFolder,
    SfmFilterField.date => switch ((date?.from, date?.to)) {
      // A whole calendar year, as "in 2023" is understood, says its year.
      (final from?, final to?) when _wholeYear(from.toUtc(), to.toUtc()) => '${from.toUtc().year}',
      (final from?, final to?) => l10n.filterDateRange(day(from), day(to)),
      (final from?, null) => l10n.filterDateFrom(day(from)),
      (null, final to?) => l10n.filterDateTo(day(to)),
      (null, null) => '',
    },
  };
}

/// From the first instant of a year to its last second.
bool _wholeYear(DateTime from, DateTime to) =>
    from == DateTime.utc(from.year) &&
    !to.isBefore(DateTime.utc(from.year, 12, 31, 23, 59, 59)) &&
    to.isBefore(DateTime.utc(from.year + 1));

/// Search: the field with name suggestions while typing, Ask instead (with "ask"), the applied
/// filters as removable chips (the inferred ones marked), the degraded notices, the hits and
/// Show more. The route leads: the search runs on opening and whenever q changes.
class SearchScreen extends ConsumerStatefulWidget {
  const SearchScreen({super.key, required this.query});

  final String query;

  @override
  ConsumerState<SearchScreen> createState() => _SearchScreenState();
}

class _SearchScreenState extends ConsumerState<SearchScreen> {
  late final _field = TextEditingController(text: widget.query);

  /// The suggestion requests and the submits so far: an answer to an older one is dropped.
  var _suggesting = 0;
  Timer? _typing;
  List<SfmFile> _suggestions = const [];

  @override
  void initState() {
    super.initState();
    _run(widget.query);
  }

  @override
  void didUpdateWidget(SearchScreen oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.query != widget.query) {
      _field.text = widget.query;
      _run(widget.query);
    }
  }

  @override
  void dispose() {
    _typing?.cancel();
    _field.dispose();
    super.dispose();
  }

  /// After this frame: providers do not change while the tree builds.
  void _run(String query) => WidgetsBinding.instance.addPostFrameCallback((_) {
    if (mounted) {
      unawaited(ref.read(searchControllerProvider.notifier).submit(query));
    }
  });

  void _changed(String text) {
    _typing?.cancel();
    final asked = ++_suggesting;
    final typed = text.trim();
    if (typed.length < 2) {
      setState(() => _suggestions = const []);
      return;
    }
    _typing = Timer(const Duration(milliseconds: 250), () async {
      try {
        final found = await ref.read(searchRepositoryProvider).suggest(typed, limit: 8);
        if (mounted && asked == _suggesting) {
          setState(() => _suggestions = found);
        }
      } on Exception {
        // Suggestions are a help: without them the field still searches.
      }
    });
  }

  void _submit(String query) {
    _typing?.cancel();
    _suggesting++; // an answer still on its way would open over the results
    setState(() => _suggestions = const []);
    context.go(Uri(path: '/search', queryParameters: {'q': query}).toString());
  }

  void _ask(String question) =>
      context.go(Uri(path: '/ask', queryParameters: {'q': question}).toString());

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final ask = ref.watch(serverInfoProvider).value?.features.contains('ask') ?? false;
    final state = ref.watch(searchControllerProvider);
    void askNow() => _ask(_field.text.trim().isEmpty ? state.query : _field.text.trim());
    final askButton = TextButton.icon(
      key: const Key('search.ask'),
      onPressed: askNow,
      icon: const Icon(Icons.question_answer_outlined),
      label: Text(l10n.searchAskInstead),
    );
    return SystemBack(
      onBack: () => context.go('/home'),
      child: Scaffold(
        appBar: AppBar(title: Text(l10n.searchTitle)),
        body: Column(
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Padding(
              padding: const EdgeInsets.fromLTRB(
                SfmTokens.space4,
                SfmTokens.space2,
                SfmTokens.space4,
                0,
              ),
              child: LayoutBuilder(
                builder: (context, constraints) => Row(
                  spacing: SfmTokens.space2,
                  children: [
                    Expanded(
                      child: SfmSearchField(
                        key: const Key('search.field'),
                        controller: _field,
                        hintText: l10n.homeSearchHint,
                        onChanged: _changed,
                        onSubmitted: _submit,
                      ),
                    ),
                    if (ask)
                      // On a phone its words would squeeze the field: the icon, with them as
                      // its tooltip.
                      constraints.maxWidth < SfmBreakpoints.medium
                          ? IconButton(
                              key: const Key('search.ask'),
                              tooltip: l10n.searchAskInstead,
                              onPressed: askNow,
                              icon: const Icon(Icons.question_answer_outlined),
                            )
                          : askButton,
                  ],
                ),
              ),
            ),
            if (_suggestions.isNotEmpty)
              Material(
                elevation: 2,
                child: Column(
                  children: [
                    for (final file in _suggestions)
                      ListTile(
                        key: Key('search.suggestion.${file.id}'),
                        leading: const Icon(Icons.insert_drive_file_outlined),
                        title: Text(file.name),
                        subtitle: Text(file.path),
                        onTap: () => context.go('/file/${file.id}'),
                      ),
                  ],
                ),
              ),
            Expanded(child: _results(context, state, ask ? askButton : null)),
          ],
        ),
      ),
    );
  }

  Widget _results(BuildContext context, SearchState state, Widget? askButton) {
    final l10n = SfmLocalizations.of(context);
    final error = state.error;
    if (error != null && state.hits.isEmpty) {
      return SfmErrorView(
        title: searchErrorText(l10n, error),
        retryLabel: l10n.actionRetry,
        onRetry: () => unawaited(ref.read(searchControllerProvider.notifier).submit(state.query)),
      );
    }
    final result = state.result;
    if (result == null) {
      // Words and not a spinner, which would keep a test's pumpAndSettle from ever ending.
      return state.loading
          ? Padding(
              padding: const EdgeInsets.all(SfmTokens.space4),
              child: Text(
                l10n.searchSearching,
                key: const Key('search.searching'),
                style: Theme.of(context).textTheme.bodyMedium
                    ?.copyWith(color: Theme.of(context).colorScheme.onSurfaceVariant),
              ),
            )
          : const SizedBox.shrink();
    }
    if (state.hits.isEmpty) {
      return Column(
        children: [
          _Filters(result: result),
          Expanded(
            child: SfmEmptyState(
              icon: Icons.search_off,
              title: l10n.searchNoResults,
              action: askButton,
            ),
          ),
        ],
      );
    }
    final locale = Localizations.localeOf(context).toLanguageTag();
    return ListView(
      key: const Key('search.results'),
      padding: const EdgeInsets.symmetric(vertical: SfmTokens.space2),
      children: [
        _Filters(result: result),
        for (final degraded in result.degraded)
          Padding(
            padding: const EdgeInsets.symmetric(
              horizontal: SfmTokens.space4,
              vertical: SfmTokens.space1,
            ),
            child: SfmBanner(
              key: Key('search.degraded.${degraded.code.name}'),
              message: degradedText(l10n, degraded, locale),
              tone: SfmTone.warning,
              icon: Icons.info_outline,
            ),
          ),
        for (final hit in state.hits) HitTile(key: ValueKey(hit.file.id), hit: hit),
        if (error != null)
          Padding(
            padding: const EdgeInsets.all(SfmTokens.space4),
            child: Text(searchErrorText(l10n, error)),
          ),
        if (result.nextCursor != null)
          Padding(
            padding: const EdgeInsets.all(SfmTokens.space4),
            child: Center(
              child: OutlinedButton(
                key: const Key('search.more'),
                onPressed: state.loadingMore
                    ? null
                    : () => unawaited(ref.read(searchControllerProvider.notifier).loadMore()),
                child: Text(l10n.searchMore),
              ),
            ),
          ),
      ],
    );
  }
}

/// The applied filters as chips (`Key('search.chip.<field>.<value>')`): the inferred ones in the
/// ai tone, every one removable.
class _Filters extends ConsumerWidget {
  const _Filters({required this.result});

  final SfmSearchResult result;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final applied = result.applied.values;
    if (applied.isEmpty) {
      return const SizedBox.shrink();
    }
    final l10n = SfmLocalizations.of(context);
    final taxonomy = ref.watch(taxonomyProvider).value ?? const [];
    final locale = Localizations.localeOf(context).toLanguageTag();
    final inferred = result.inferred.values;
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: SfmTokens.space4, vertical: SfmTokens.space1),
      child: Wrap(
        spacing: SfmTokens.space2,
        runSpacing: SfmTokens.space2,
        children: [
          for (final value in applied)
            if (inferred.contains(value))
              Tooltip(
                key: Key('search.chip.${value.field.name}.${value.value ?? ''}'),
                message: l10n.searchInferredTooltip,
                child: _chip(context, ref, value, locale, taxonomy, inferred: true),
              )
            else
              KeyedSubtree(
                key: Key('search.chip.${value.field.name}.${value.value ?? ''}'),
                child: _chip(context, ref, value, locale, taxonomy, inferred: false),
              ),
        ],
      ),
    );
  }

  Widget _chip(
    BuildContext context,
    WidgetRef ref,
    SfmFilterValue value,
    String locale,
    List<SfmTaxonomyCategory> taxonomy, {
    required bool inferred,
  }) {
    final l10n = SfmLocalizations.of(context);
    return SfmChip(
      label: filterLabel(l10n, result.applied, value, taxonomy, locale),
      tone: inferred ? SfmTone.ai : SfmTone.neutral,
      icon: inferred ? Icons.auto_awesome : null,
      deleteTooltip: l10n.searchRemoveFilter,
      onDeleted: () => unawaited(ref.read(searchControllerProvider.notifier).remove(value)),
    );
  }
}
