// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:async';

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';

/// The first page of a list of files; the saved copy (offline) when the server cannot be reached.
/// Dropped when no screen shows it, so the next visit asks the server again.
final filesListProvider = FutureProvider.autoDispose.family<Fresh<SfmPage<SfmFile>>, SfmFileQuery>(
  (ref, query) => ref.watch(filesRepositoryProvider).list(query),
);

/// One file; the saved copy (offline) when the server cannot be reached.
final fileProvider = FutureProvider.autoDispose.family<Fresh<SfmFile>, String>(
  (ref, id) => ref.watch(filesRepositoryProvider).file(id),
);

/// A folder's children in one order.
class ChildrenQuery {
  const ChildrenQuery(this.folderId, {this.sort = SfmNodeSort.name});

  final String folderId;
  final SfmNodeSort sort;

  @override
  bool operator ==(Object other) =>
      other is ChildrenQuery && other.folderId == folderId && other.sort == sort;

  @override
  int get hashCode => Object.hash(folderId, sort);
}

/// The first page of a folder's children, folders first; the saved copy (offline) when the server
/// cannot be reached.
final childrenProvider = FutureProvider.autoDispose.family<Fresh<SfmPage<SfmNode>>, ChildrenQuery>(
  (ref, query) => ref.watch(nodesRepositoryProvider).children(query.folderId, sort: query.sort),
);

/// One node with its ancestors; the saved copy (offline) when the server cannot be reached.
final nodeProvider = FutureProvider.autoDispose.family<Fresh<SfmNode>, String>(
  (ref, id) => ref.watch(nodesRepositoryProvider).node(id),
);

/// The id of the personal space's root.
final personalRootProvider = FutureProvider.autoDispose<String>(
  (ref) => ref.watch(nodesRepositoryProvider).personalRootId(),
);

enum BrowseView { list, grid }

const _browseViewKey = 'browse.view';

/// Grid or list, kept in the setting "browse.view".
final browseViewProvider = NotifierProvider<BrowseViewController, BrowseView>(
  BrowseViewController.new,
);

class BrowseViewController extends Notifier<BrowseView> {
  var _chosen = false; // a choice made before the saved one arrived wins

  @override
  BrowseView build() {
    unawaited(
      ref.watch(localCacheProvider).setting(_browseViewKey).then((saved) {
        final view = BrowseView.values.asNameMap()[saved];
        if (ref.mounted && !_chosen && view != null) {
          state = view;
        }
      }),
    );
    return BrowseView.list;
  }

  void toggle() {
    _chosen = true;
    state = state == BrowseView.list ? BrowseView.grid : BrowseView.list;
    unawaited(ref.read(localCacheProvider).putSetting(_browseViewKey, state.name));
  }
}

/// The folder the browser shows, so shares and drops land there; null outside the browser.
final currentFolderProvider = NotifierProvider<CurrentFolder, SfmNode?>(CurrentFolder.new);

class CurrentFolder extends Notifier<SfmNode?> {
  @override
  SfmNode? build() => null;

  // Both may come after the app was torn down (a screen leaves once the tree has settled).
  void show(SfmNode folder) {
    if (ref.mounted) {
      state = folder;
    }
  }

  /// Clears it if it is still [folderId] (another folder may have been shown since).
  void leave(String folderId) {
    if (ref.mounted && state?.id == folderId) {
      state = null;
    }
  }
}

/// This device's transfers as they change.
final transfersProvider = StreamProvider<List<Transfer>>(
  (ref) => ref.watch(transferManagerProvider).transfers,
);

/// The whole trash, page after page: each item must be reachable, to restore it or to delete it
/// for good.
final trashProvider = FutureProvider.autoDispose<List<SfmNode>>((ref) async {
  final nodes = ref.watch(nodesRepositoryProvider);
  final items = <SfmNode>[];
  String? cursor;
  do {
    final page = await nodes.trashed(cursor: cursor);
    items.addAll(page.items);
    cursor = page.nextCursor;
  } while (cursor != null);
  return items;
});

/// The signed-in user's sessions, this device's marked current.
final sessionsProvider = FutureProvider.autoDispose<List<SfmSession>>((ref) async {
  final api = ref.watch(apiProvider);
  return api == null ? const [] : [for (final s in await api.auth.sessions()) sessionFromApi(s)];
});

/// Every user, page after page (admins only).
final usersProvider = FutureProvider.autoDispose<List<SfmUser>>((ref) async {
  final api = ref.watch(apiProvider);
  if (api == null) {
    return const [];
  }
  final users = <SfmUser>[];
  String? cursor;
  do {
    final page = await api.admin.users(cursor: cursor);
    users.addAll(page.items.map(userFromApi));
    cursor = page.nextCursor;
  } while (cursor != null);
  return users;
});

/// What the downloaded files take on this device; measured again when a download finishes or the
/// transfers are forgotten (another account signed in), as the shell keeps Settings built.
final downloadsSizeProvider = FutureProvider.autoDispose<int>((ref) {
  ref.watch(
    transfersProvider.select(
      (transfers) => transfers.value
          ?.where((t) => t.kind == TransferKind.download && t.status == TransferStatus.completed)
          .length,
    ),
  );
  return ref.watch(localCacheProvider).downloadsSize();
});
