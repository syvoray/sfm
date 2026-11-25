// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter/gestures.dart';
import 'package:flutter/services.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:go_router/go_router.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_core/platform.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../../../extension_points.dart';
import '../../formatting.dart';
import '../../l10n/sfm_localizations.dart';
import '../../providers.dart';
import '../../widgets/offline_banner.dart';
import '../../widgets/system_back.dart';
import '../../widgets/thumbnail_image.dart';
import '../error_messages.dart';
import 'drag_and_drop.dart';
import 'node_actions.dart';
import 'selection.dart';

enum _Action { open, rename, move, copy, download, trash }

enum _ScreenAction { newFolder, uploadFiles, uploadFolder, favorites, trash }

/// A folder: its path, its children as a list or a grid, selection, menus, moves and uploads.
/// Below 900 px a tap opens and a long press selects (and drags); from 900 px a click selects
/// (Ctrl or Cmd adds, Shift adds the run) and a double click opens.
class BrowseScreen extends ConsumerStatefulWidget {
  const BrowseScreen({super.key, required this.nodeId, this.systemBack = true});

  /// A folder id, or root for the root of the personal space (the location then takes its id).
  final String nodeId;

  /// Whether Android's back is this screen's (false beside a file's detail, whose back it is).
  final bool systemBack;

  @override
  ConsumerState<BrowseScreen> createState() => _BrowseScreenState();
}

class _BrowseScreenState extends ConsumerState<BrowseScreen> {
  var _sort = SfmNodeSort.name;
  var _selected = <String>{};
  String? _anchor; // where a Shift+click run starts
  String? _lastTapId; // a second click on it soon after opens it
  DateTime? _lastTapAt;
  Offset? _pointer; // where the last press was: a menu opened by a long press shows there
  SfmPage<SfmNode>? _firstPage; // the pages after it come as the list reaches its end
  final _more = <SfmNode>[];
  String? _cursor;
  var _loadingMore = false;
  SfmNode? _shown; // what currentFolderProvider was last told
  CurrentFolder? _currentFolder;
  // Read in build, for the parts built later (rows, bars) where watching is not allowed.
  var _view = BrowseView.list;
  final _focus = FocusNode(debugLabel: 'browse');
  var _visible = false;
  var _badgeBuilders = const <Widget? Function(BuildContext, SfmFile)>[];
  PlatformCapabilities? _capabilities;

  @override
  void didUpdateWidget(BrowseScreen oldWidget) {
    super.didUpdateWidget(oldWidget);
    if (oldWidget.nodeId != widget.nodeId) {
      _selected = {};
      _anchor = null;
    }
  }

  @override
  void dispose() {
    _focus.dispose();
    final shown = _shown;
    final currentFolder = _currentFolder;
    if (shown != null && currentFolder != null) {
      // Once the tree has settled: providers do not change while widgets unmount.
      scheduleMicrotask(() => currentFolder.leave(shown.id));
    }
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    if (widget.nodeId == 'root') {
      return const _PersonalRoot();
    }
    final folderId = widget.nodeId;
    final query = ChildrenQuery(folderId, sort: _sort);
    final folder = ref.watch(nodeProvider(folderId)).value?.value;
    final children = ref.watch(childrenProvider(query));
    _view = ref.watch(browseViewProvider);
    _badgeBuilders = ref.watch(fileBadgeBuildersProvider);
    _capabilities = ref.watch(platformServicesProvider).capabilities;
    final visible = TickerMode.valuesOf(context).enabled;
    _publish(folder, visible: visible);
    if (visible && !_visible) {
      // Shown again (the shell keeps every destination built): its shortcuts need the focus,
      // which autofocus gives only the first time.
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted && _visible) {
          _focus.requestFocus();
        }
      });
    }
    _visible = visible;
    final page = children.value?.value;
    if (!identical(page, _firstPage)) {
      _firstPage = page;
      _more.clear();
      _cursor = page?.nextCursor;
    }
    final items = [...?page?.items, ..._more];
    final selected = [
      for (final n in items)
        if (_selected.contains(n.id)) n,
    ];
    return LayoutBuilder(
      builder: (context, constraints) {
        final wide = constraints.maxWidth >= SfmBreakpoints.listDetail;
        return SystemBack(
          onBack: widget.systemBack ? () => _systemBack(folder) : null,
          child: Scaffold(
            appBar: selected.isEmpty
                ? _folderBar(
                    folder,
                    folderId,
                    compact: constraints.maxWidth < SfmBreakpoints.medium,
                  )
                : _selectionBar(selected, folderId),
            floatingActionButton: selected.isEmpty
                ? FloatingActionButton(
                    // No hero: the shell keeps every branch built, and two buttons with the
                    // default tag in one route fail when it leaves (sign out); these have
                    // nowhere to fly to.
                    heroTag: null,
                    tooltip: SfmLocalizations.of(context).actionUploadFiles,
                    onPressed: () => unawaited(NodeActions(context).uploadFiles(folderId)),
                    child: const Icon(Icons.upload_file),
                  )
                : null,
            body: CallbackShortcuts(
              bindings: _shortcuts(items, selected, folderId),
              child: Focus(
                focusNode: _focus,
                autofocus: true,
                child: Listener(
                  onPointerDown: (event) => _pointer = event.position,
                  child: RefreshIndicator(
                    onRefresh: () => ref.refresh(childrenProvider(query).future),
                    child: CustomScrollView(
                      slivers: [
                        SliverToBoxAdapter(child: _path(folder)),
                        if (children.value?.offline ?? false)
                          const SliverToBoxAdapter(
                            child: Padding(
                              padding: EdgeInsets.symmetric(horizontal: SfmTokens.space4),
                              child: OfflineBanner(),
                            ),
                          ),
                        ..._body(children, items, query, wide: wide),
                      ],
                    ),
                  ),
                ),
              ),
            ),
          ),
        );
      },
    );
  }

  /// Tells currentFolderProvider which folder shows, after the frame; none while this branch is
  /// hidden behind another destination.
  void _publish(SfmNode? folder, {required bool visible}) {
    final shown = visible ? folder : null;
    if (shown == _shown) {
      return;
    }
    final previous = _shown;
    _shown = shown;
    final CurrentFolder currentFolder = _currentFolder ?? ref.read(currentFolderProvider.notifier);
    _currentFolder = currentFolder;
    WidgetsBinding.instance.addPostFrameCallback((_) {
      if (shown != null) {
        currentFolder.show(shown);
      } else if (previous != null) {
        currentFolder.leave(previous.id);
      }
    });
  }

  Widget _path(SfmNode? folder) {
    if (folder == null) {
      return const SizedBox.shrink();
    }
    final l10n = SfmLocalizations.of(context);
    final path = [
      for (final a in folder.ancestors) SfmCrumb(id: a.id, label: a.name),
      SfmCrumb(id: folder.id, label: folder.name),
    ];
    return Padding(
      padding: const EdgeInsets.symmetric(horizontal: SfmTokens.space4, vertical: SfmTokens.space2),
      child: SfmBreadcrumbs(
        // The space's root has no name of its own.
        items: [
          for (final (i, crumb) in path.indexed)
            i == 0 ? SfmCrumb(id: crumb.id, label: l10n.rootFolderName) : crumb,
        ],
        onSelected: (id) => context.go('/browse/$id'),
        dropTargetBuilder: (crumb, child) => FolderDropTarget(
          folderId: crumb.id,
          onDrop: (nodes, to) => unawaited(NodeActions(context).moveTo(nodes, to)),
          child: child,
        ),
      ),
    );
  }

  List<Widget> _body(
    AsyncValue<Fresh<SfmPage<SfmNode>>> children,
    List<SfmNode> items,
    ChildrenQuery query, {
    required bool wide,
  }) {
    final l10n = SfmLocalizations.of(context);
    Widget item(BuildContext context, int i) => _item(items, items[i], query.folderId, wide: wide);
    return switch (children) {
      AsyncData() when items.isEmpty => [
        SliverFillRemaining(
          hasScrollBody: false,
          child: SfmEmptyState(icon: Icons.folder_open, title: l10n.browseEmpty),
        ),
      ],
      AsyncData() => [
        if (_view == BrowseView.list)
          SliverList.builder(itemCount: items.length, itemBuilder: item)
        else
          SliverPadding(
            padding: const EdgeInsets.all(SfmTokens.space4),
            sliver: SliverGrid.builder(
              gridDelegate: const SliverGridDelegateWithMaxCrossAxisExtent(
                maxCrossAxisExtent: 180,
                mainAxisSpacing: SfmTokens.space3,
                crossAxisSpacing: SfmTokens.space3,
                childAspectRatio: 0.75,
              ),
              itemCount: items.length,
              itemBuilder: item,
            ),
          ),
        if (_cursor case final cursor?)
          SliverToBoxAdapter(
            child: _LoadMore(key: ValueKey(cursor), onShown: () => _loadMore(query)),
          ),
        const SliverToBoxAdapter(child: SizedBox(height: SfmTokens.space16)), // the button's room
      ],
      AsyncError(:final error) => [
        SliverFillRemaining(
          hasScrollBody: false,
          child: SfmErrorView(
            title: messageForError(l10n, error),
            retryLabel: l10n.actionRetry,
            onRetry: () => ref.invalidate(childrenProvider(query)),
          ),
        ),
      ],
      _ => [
        const SliverFillRemaining(
          hasScrollBody: false,
          child: Center(child: CircularProgressIndicator()),
        ),
      ],
    };
  }

  Widget _item(List<SfmNode> items, SfmNode n, String folderId, {required bool wide}) {
    final l10n = SfmLocalizations.of(context);
    final locale = Localizations.localeOf(context).toLanguageTag();
    final selected = _selected.contains(n.id);
    final date = formatDateTime(n.updatedAt, locale);
    final subtitle = n.isFolder ? date : l10n.fileSubtitle(formatBytes(n.size, locale), date);
    final badges = [
      if (n.file case final file?)
        for (final build in _badgeBuilders) ?build(context, file),
    ];
    final thumbnail = FileThumbnail(
      nodeId: n.id,
      versionId: n.currentVersionId,
      mediaKind: n.file?.mediaKind,
      mime: n.mime,
      isFolder: n.isFolder,
      size: _view == BrowseView.list ? 48 : 72,
    );
    void onTap() => _tap(n, items, wide: wide);
    void onSecondaryTapDown(TapDownDetails details) =>
        unawaited(_menu(n, folderId, details.globalPosition));
    Widget child = _view == BrowseView.list
        ? SfmFileRow(
            title: n.name,
            subtitle: subtitle,
            leading: thumbnail,
            badges: badges,
            trailing: _menuButton(n, folderId),
            selected: selected,
            onTap: onTap,
            onSecondaryTapDown: onSecondaryTapDown,
          )
        : SfmFileTile(
            title: n.name,
            subtitle: subtitle,
            thumbnail: thumbnail,
            badges: badges,
            selected: selected,
            onTap: onTap,
            onSecondaryTapDown: onSecondaryTapDown,
          );
    if (wide) {
      // A touch held on a wide layout opens the menu; a mouse held still is how a drag starts.
      // Below 900 px the long press belongs to the drag, which also selects.
      child = GestureDetector(
        supportedDevices: const {
          PointerDeviceKind.touch,
          PointerDeviceKind.stylus,
          PointerDeviceKind.invertedStylus,
        },
        onLongPress: () => unawaited(_menu(n, folderId, _pointer)),
        child: child,
      );
    }
    if (n.isFolder) {
      child = FolderDropTarget(
        folderId: n.id,
        onDrop: (nodes, to) => unawaited(NodeActions(context).moveTo(nodes, to)),
        child: child,
      );
    }
    return draggableNode(
      nodes: selected
          ? [
              for (final m in items)
                if (_selected.contains(m.id)) m,
            ]
          : [n],
      wide: wide,
      onDragStarted: wide ? null : () => _select(n),
      child: child,
    );
  }

  void _tap(SfmNode n, List<SfmNode> items, {required bool wide}) {
    if (!wide) {
      if (_selected.isEmpty) {
        _open(n);
      } else {
        setState(
          () => _selected = clickSelection(
            selected: _selected,
            order: const [],
            id: n.id,
            toggle: true,
          ),
        );
      }
      return;
    }
    final now = DateTime.now();
    final last = _lastTapAt;
    final twice = _lastTapId == n.id && last != null && now.difference(last) <= kDoubleTapTimeout;
    _lastTapId = twice ? null : n.id;
    _lastTapAt = now;
    if (twice) {
      _open(n);
      return;
    }
    final keys = HardwareKeyboard.instance;
    setState(() {
      _selected = clickSelection(
        selected: _selected,
        order: [for (final m in items) m.id],
        id: n.id,
        anchor: _anchor,
        toggle: keys.isControlPressed || keys.isMetaPressed,
        range: keys.isShiftPressed,
      );
      if (!keys.isShiftPressed) {
        _anchor = n.id;
      }
    });
  }

  void _select(SfmNode n) => setState(() {
    _selected = {..._selected, n.id};
    _anchor = n.id;
  });

  void _selectAll(List<SfmNode> items) => setState(() => _selected = {for (final n in items) n.id});

  /// Android's back: ends a selection, else goes up a folder, else to Home.
  void _systemBack(SfmNode? folder) {
    if (_selected.isNotEmpty) {
      _clearSelection();
    } else if (folder?.parentId case final parentId?) {
      context.go('/browse/$parentId');
    } else {
      context.go('/home');
    }
  }

  void _clearSelection() {
    if (mounted && _selected.isNotEmpty) {
      setState(() {
        _selected = {};
        _anchor = null;
      });
    }
  }

  void _open(SfmNode n) => context.go(n.isFolder ? '/browse/${n.id}' : '/file/${n.id}');

  Map<ShortcutActivator, VoidCallback> _shortcuts(
    List<SfmNode> items,
    List<SfmNode> selected,
    String folderId,
  ) {
    void trash() {
      if (selected.isNotEmpty) {
        unawaited(_run(_Action.trash, selected, folderId));
      }
    }

    return {
      const SingleActivator(LogicalKeyboardKey.delete): trash,
      const SingleActivator(LogicalKeyboardKey.backspace, meta: true): trash,
      const SingleActivator(LogicalKeyboardKey.f2): () {
        if (selected.length == 1) {
          unawaited(_run(_Action.rename, selected, folderId));
        }
      },
      const SingleActivator(LogicalKeyboardKey.keyA, control: true): () => _selectAll(items),
      const SingleActivator(LogicalKeyboardKey.keyA, meta: true): () => _selectAll(items),
      const SingleActivator(LogicalKeyboardKey.escape): _clearSelection,
      const SingleActivator(LogicalKeyboardKey.enter): () {
        if (selected.length == 1) {
          _open(selected.single);
        }
      },
    };
  }

  Future<void> _run(_Action action, List<SfmNode> nodes, String folderId) async {
    final actions = NodeActions(context);
    switch (action) {
      case _Action.open:
        _open(nodes.single);
      case _Action.rename:
        await actions.rename(nodes.single);
      case _Action.move:
        await actions.move(nodes, folderId);
        _clearSelection();
      case _Action.copy:
        await actions.copy(nodes, folderId);
      case _Action.download:
        await actions.download(nodes);
      case _Action.trash:
        await actions.trash(nodes);
        _clearSelection();
    }
  }

  List<PopupMenuEntry<_Action>> _menuItems(SfmNode n) {
    final l10n = SfmLocalizations.of(context);
    return [
      PopupMenuItem(value: _Action.open, child: Text(l10n.actionOpen)),
      PopupMenuItem(value: _Action.rename, child: Text(l10n.actionRename)),
      PopupMenuItem(value: _Action.move, child: Text(l10n.actionMove)),
      PopupMenuItem(value: _Action.copy, child: Text(l10n.actionCopy)),
      if (!n.isFolder) PopupMenuItem(value: _Action.download, child: Text(l10n.actionDownload)),
      PopupMenuItem(value: _Action.trash, child: Text(l10n.actionMoveToTrash)),
    ];
  }

  Widget _menuButton(SfmNode n, String folderId) => PopupMenuButton<_Action>(
    key: Key('node.menu.${n.id}'),
    itemBuilder: (context) => _menuItems(n),
    onSelected: (action) => unawaited(_run(action, [n], folderId)),
  );

  /// The item's menu at [at] (a right click, or a long press on a desktop layout).
  Future<void> _menu(SfmNode n, String folderId, Offset? at) async {
    final overlay = Overlay.of(context).context.findRenderObject()! as RenderBox;
    final point = at ?? overlay.size.center(Offset.zero);
    final chosen = await showMenu<_Action>(
      context: context,
      position: RelativeRect.fromRect(point & Size.zero, Offset.zero & overlay.size),
      items: _menuItems(n),
    );
    if (chosen != null && mounted) {
      await _run(chosen, [n], folderId);
    }
  }

  AppBar _folderBar(SfmNode? folder, String folderId, {required bool compact}) {
    final l10n = SfmLocalizations.of(context);
    final folderUpload = _capabilities?.folderUpload ?? false;
    final parentId = folder?.parentId;
    return AppBar(
      automaticallyImplyLeading: false,
      leading: parentId == null
          ? null
          : BackButton(onPressed: () => context.go('/browse/$parentId')),
      title: Text(folder == null ? '' : (parentId == null ? l10n.rootFolderName : folder.name)),
      actions: [
        IconButton(
          tooltip: l10n.actionNewFolder,
          icon: const Icon(Icons.create_new_folder_outlined),
          onPressed: () => unawaited(NodeActions(context).newFolder(folderId)),
        ),
        if (folderUpload)
          IconButton(
            tooltip: l10n.actionUploadFolder,
            icon: const Icon(Icons.drive_folder_upload_outlined),
            onPressed: () => unawaited(NodeActions(context).uploadFolder(folderId)),
          ),
        IconButton(
          key: const Key('browse.view'),
          tooltip: _view == BrowseView.list ? l10n.browseViewGrid : l10n.browseViewList,
          icon: Icon(_view == BrowseView.list ? Icons.grid_view : Icons.view_list),
          onPressed: () => ref.read(browseViewProvider.notifier).toggle(),
        ),
        PopupMenuButton<SfmNodeSort>(
          tooltip: l10n.sortTooltip,
          icon: const Icon(Icons.sort),
          initialValue: _sort,
          onSelected: (sort) => setState(() => _sort = sort),
          itemBuilder: (context) => [
            for (final (sort, label) in [
              (SfmNodeSort.name, l10n.sortName),
              (SfmNodeSort.recent, l10n.sortRecent),
              (SfmNodeSort.size, l10n.sortSize),
            ])
              PopupMenuItem(value: sort, child: Text(label)),
          ],
        ),
        PopupMenuButton<_ScreenAction>(
          onSelected: (action) {
            final actions = NodeActions(context);
            switch (action) {
              case _ScreenAction.newFolder:
                unawaited(actions.newFolder(folderId));
              case _ScreenAction.uploadFiles:
                unawaited(actions.uploadFiles(folderId));
              case _ScreenAction.uploadFolder:
                unawaited(actions.uploadFolder(folderId));
              case _ScreenAction.favorites:
                context.go('/favorites');
              case _ScreenAction.trash:
                context.go('/trash');
            }
          },
          itemBuilder: (context) => [
            PopupMenuItem(value: _ScreenAction.newFolder, child: Text(l10n.actionNewFolder)),
            PopupMenuItem(value: _ScreenAction.uploadFiles, child: Text(l10n.actionUploadFiles)),
            if (folderUpload)
              PopupMenuItem(
                value: _ScreenAction.uploadFolder,
                child: Text(l10n.actionUploadFolder),
              ),
            // Below 600 px Favorites and Trash have no place in the navigation bar.
            if (compact) ...[
              const PopupMenuDivider(),
              PopupMenuItem(value: _ScreenAction.favorites, child: Text(l10n.navFavorites)),
              PopupMenuItem(value: _ScreenAction.trash, child: Text(l10n.navTrash)),
            ],
          ],
        ),
      ],
    );
  }

  AppBar _selectionBar(List<SfmNode> nodes, String folderId) {
    final l10n = SfmLocalizations.of(context);
    void run(_Action action) => unawaited(_run(action, nodes, folderId));
    return AppBar(
      leading: CloseButton(onPressed: _clearSelection),
      title: Text(l10n.selectedCount(nodes.length)),
      actions: [
        if (nodes.length == 1)
          IconButton(
            tooltip: l10n.actionRename,
            icon: const Icon(Icons.drive_file_rename_outline),
            onPressed: () => run(_Action.rename),
          ),
        IconButton(
          tooltip: l10n.actionMove,
          icon: const Icon(Icons.drive_file_move_outline),
          onPressed: () => run(_Action.move),
        ),
        IconButton(
          tooltip: l10n.actionCopy,
          icon: const Icon(Icons.copy_outlined),
          onPressed: () => run(_Action.copy),
        ),
        if (nodes.every((n) => !n.isFolder))
          IconButton(
            tooltip: l10n.actionDownload,
            icon: const Icon(Icons.download_outlined),
            onPressed: () => run(_Action.download),
          ),
        IconButton(
          tooltip: l10n.actionMoveToTrash,
          icon: const Icon(Icons.delete_outline),
          onPressed: () => run(_Action.trash),
        ),
      ],
    );
  }

  Future<void> _loadMore(ChildrenQuery query) async {
    final cursor = _cursor;
    if (_loadingMore || cursor == null) {
      return;
    }
    _loadingMore = true;
    final l10n = SfmLocalizations.of(context);
    final messenger = ScaffoldMessenger.of(context);
    final first = _firstPage;
    try {
      final next = await ref
          .read(nodesRepositoryProvider)
          .children(query.folderId, sort: query.sort, cursor: cursor);
      if (mounted && identical(first, _firstPage)) {
        setState(() {
          _more.addAll(next.value.items);
          _cursor = next.value.nextCursor;
        });
      }
    } on Exception catch (e) {
      messenger.showSnackBar(SnackBar(content: Text(messageForError(l10n, e))));
    } finally {
      _loadingMore = false;
    }
  }
}

/// Finds the personal space's root and puts its id in the location.
class _PersonalRoot extends ConsumerWidget {
  const _PersonalRoot();

  @override
  Widget build(BuildContext context, WidgetRef ref) {
    final l10n = SfmLocalizations.of(context);
    final root = ref.watch(personalRootProvider);
    if (root case AsyncData(:final value)) {
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (context.mounted) {
          context.go('/browse/$value');
        }
      });
    }
    return Scaffold(
      appBar: AppBar(title: Text(l10n.rootFolderName)),
      body: switch (root) {
        AsyncError(:final error) => SfmErrorView(
          title: messageForError(l10n, error),
          retryLabel: l10n.actionRetry,
          onRetry: () => ref.invalidate(personalRootProvider),
        ),
        _ => const Center(child: CircularProgressIndicator()),
      },
    );
  }
}

/// The spinner at the end of a list with more pages; shown, it asks for the next one.
class _LoadMore extends StatefulWidget {
  const _LoadMore({super.key, required this.onShown});

  final VoidCallback onShown;

  @override
  State<_LoadMore> createState() => _LoadMoreState();
}

class _LoadMoreState extends State<_LoadMore> {
  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addPostFrameCallback((_) => widget.onShown());
  }

  @override
  Widget build(BuildContext context) => const Padding(
    padding: EdgeInsets.all(SfmTokens.space4),
    child: Center(child: CircularProgressIndicator()),
  );
}
