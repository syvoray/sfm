// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';
import 'dart:math';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../../extension_points.dart';
import '../../l10n/sfm_localizations.dart';
import '../../providers.dart';
import '../../router.dart';
import '../../widgets/offline_banner.dart';
import '../../widgets/system_back.dart';
import '../browse/browse_screen.dart';
import '../error_messages.dart';
import 'file_actions.dart';

/// A file: name, badges, favorite, Download and Open with, then the tabs of fileDetailTabsProvider
/// (the one the route names, else the first). From 900 px the file's folder is listed beside it.
class FileDetailScreen extends ConsumerWidget {
  const FileDetailScreen({super.key, required this.args});

  final FileRouteArgs args;

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = SfmLocalizations.of(context);
    final file = ref.watch(fileProvider(args.nodeId));
    final detail = switch (file) {
      AsyncData(:final value) => _Detail(
        // A new link to the file (another tab, page or point in time) starts it over there.
        key: ValueKey(args.toLocation()),
        file: value.value,
        offline: value.offline,
        args: args,
      ),
      AsyncError(:final error) => Scaffold(
        appBar: AppBar(),
        body: SfmErrorView(
          title: messageForError(l10n, error),
          retryLabel: l10n.actionRetry,
          onRetry: () => ref.invalidate(fileProvider(args.nodeId)),
        ),
      ),
      _ => Scaffold(
        appBar: AppBar(),
        body: const Center(child: CircularProgressIndicator()),
      ),
    };
    final parentId = file.value?.value.parentId;
    return LayoutBuilder(
      builder: (context, constraints) =>
          !SfmBreakpoints.showsListAndDetail(constraints.maxWidth) || parentId == null
          ? detail
          : Row(
              children: [
                SizedBox(width: 360, child: BrowseScreen(nodeId: parentId, systemBack: false)),
                const VerticalDivider(width: 1),
                Expanded(child: detail),
              ],
            ),
    );
  }
}

class _Detail extends ConsumerStatefulWidget {
  const _Detail({super.key, required this.file, required this.offline, required this.args});

  final SfmFile file;
  final bool offline;
  final FileRouteArgs args;

  @override
  ConsumerState<_Detail> createState() => _DetailState();
}

class _DetailState extends ConsumerState<_Detail> {
  var _favoriteBusy = false;

  Future<void> _toggleFavorite() async {
    final l10n = SfmLocalizations.of(context);
    final messenger = ScaffoldMessenger.of(context);
    // The lists are dropped also when the user has moved on before the answer: not with ref.
    final container = ProviderScope.containerOf(context, listen: false);
    setState(() => _favoriteBusy = true);
    try {
      await container
          .read(filesRepositoryProvider)
          .setFavorite(widget.file.id, !widget.file.favorite);
      container
        ..invalidate(fileProvider(widget.file.id))
        ..invalidate(filesListProvider);
    } on Exception catch (e) {
      messenger.showSnackBar(SnackBar(content: Text(messageForError(l10n, e))));
    } finally {
      if (mounted) {
        setState(() => _favoriteBusy = false);
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final l10n = SfmLocalizations.of(context);
    final file = widget.file;
    final tabs = ref.watch(fileDetailTabsProvider);
    final compact = MediaQuery.sizeOf(context).width < SfmBreakpoints.medium;
    final badges = [
      for (final build in ref.watch(fileBadgeBuildersProvider)) ?build(context, file),
    ];
    return FileRouteScope(
      args: widget.args,
      child: DefaultTabController(
        length: tabs.length,
        initialIndex: max(0, tabs.indexWhere((t) => t.id == widget.args.tab)),
        child: SystemBack(
          onBack: () => context.go('/browse/${file.parentId}'),
          child: Scaffold(
            appBar: AppBar(
              automaticallyImplyLeading: false,
              leading: BackButton(onPressed: () => context.go('/browse/${file.parentId}')),
              title: Text(file.name),
              actions: [
                IconButton(
                  key: const Key('file.favorite'),
                  tooltip: file.favorite ? l10n.actionUnfavorite : l10n.actionFavorite,
                  icon: _favoriteBusy
                      ? const SizedBox.square(
                          dimension: 20,
                          child: CircularProgressIndicator(strokeWidth: 2),
                        )
                      : Icon(file.favorite ? Icons.star : Icons.star_outline),
                  onPressed: _favoriteBusy ? null : () => unawaited(_toggleFavorite()),
                ),
                IconButton(
                  tooltip: l10n.actionDownload,
                  icon: const Icon(Icons.download_outlined),
                  onPressed: () => unawaited(downloadFile(context, ref, file)),
                ),
                IconButton(
                  tooltip: l10n.actionOpenWith,
                  icon: const Icon(Icons.open_in_new),
                  onPressed: () => unawaited(openWithPlatform(context, ref, file)),
                ),
              ],
              // On a phone the tabs scroll: five of them would share its width and clip their names.
              bottom: compact
                  ? TabBar(
                      isScrollable: true,
                      tabAlignment: TabAlignment.start,
                      tabs: [for (final t in tabs) Tab(text: t.label(context))],
                    )
                  : TabBar(tabs: [for (final t in tabs) Tab(text: t.label(context))]),
            ),
            body: Column(
              children: [
                if (widget.offline)
                  const Padding(
                    padding: EdgeInsets.fromLTRB(
                      SfmTokens.space4,
                      SfmTokens.space2,
                      SfmTokens.space4,
                      0,
                    ),
                    child: OfflineBanner(),
                  ),
                if (badges.isNotEmpty)
                  Padding(
                    padding: const EdgeInsets.fromLTRB(
                      SfmTokens.space4,
                      SfmTokens.space2,
                      SfmTokens.space4,
                      0,
                    ),
                    child: Align(
                      alignment: AlignmentDirectional.centerStart,
                      child: Wrap(spacing: SfmTokens.space2, children: badges),
                    ),
                  ),
                Expanded(
                  // Tabs change by the bar only: a swipe belongs to the preview (zoom, PDF pages).
                  child: TabBarView(
                    physics: const NeverScrollableScrollPhysics(),
                    children: [for (final t in tabs) t.builder(context, file)],
                  ),
                ),
              ],
            ),
          ),
        ),
      ),
    );
  }
}
