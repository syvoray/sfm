// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:sfm_core/sfm_core.dart';

import '../router.dart';

/// Where a passage opens: a note -> the notes tab with `note=<id>`; a page -> the preview at that
/// page; a time -> the preview at that time; nothing -> the file. A note comes first: the time
/// of a voice note's passage is in the note, not in the file.
String fileLocation(String nodeId, {SfmLocator? locator}) {
  final noteId = locator?.noteId;
  final page = locator?.page;
  final start = locator?.start;
  if (noteId != null) {
    final notes = FileRouteArgs(nodeId: nodeId, tab: 'notes').toLocation();
    return '$notes&${Uri(queryParameters: {'note': noteId}).query}';
  }
  if (page != null) {
    return FileRouteArgs(nodeId: nodeId, tab: 'preview', page: page).toLocation();
  }
  if (start != null) {
    return FileRouteArgs(nodeId: nodeId, tab: 'preview', position: start).toLocation();
  }
  return FileRouteArgs(nodeId: nodeId).toLocation();
}
