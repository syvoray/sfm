// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:math';

/// The selection after a click on [id], with [order] the listed order: [id] alone; with
/// [toggle] (Ctrl or Cmd) [id] added or taken out; with [range] (Shift) the run from [anchor] to
/// [id], added to the selection when [toggle] is also held.
Set<String> clickSelection({
  required Set<String> selected,
  required List<String> order,
  required String id,
  String? anchor,
  bool toggle = false,
  bool range = false,
}) {
  final from = anchor == null ? -1 : order.indexOf(anchor);
  final to = order.indexOf(id);
  if (range && from >= 0 && to >= 0) {
    final run = order.sublist(min(from, to), max(from, to) + 1);
    return toggle ? {...selected, ...run} : run.toSet();
  }
  if (toggle) {
    return selected.contains(id) ? ({...selected}..remove(id)) : {...selected, id};
  }
  return {id};
}
