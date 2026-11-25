// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_app/src/screens/browse/selection.dart';

void main() {
  const order = ['a', 'b', 'c', 'd'];
  Set<String> click(
    Set<String> selected,
    String id, {
    String? anchor,
    bool toggle = false,
    bool range = false,
  }) => clickSelection(
    selected: selected,
    order: order,
    id: id,
    anchor: anchor,
    toggle: toggle,
    range: range,
  );

  test('a click selects the item alone; Ctrl adds or takes it out', () {
    expect(click({'a', 'b'}, 'c'), {'c'});
    expect(click({'a'}, 'c', toggle: true), {'a', 'c'});
    expect(click({'a', 'c'}, 'c', toggle: true), {'a'});
  });

  test('Shift selects the run from the anchor, either way; with Ctrl it adds the run', () {
    expect(click({'b'}, 'd', anchor: 'b', range: true), {'b', 'c', 'd'});
    expect(click({'d'}, 'b', anchor: 'd', range: true), {'b', 'c', 'd'});
    expect(click({'a'}, 'd', anchor: 'c', range: true, toggle: true), {'a', 'c', 'd'});
    expect(click({'a'}, 'c', range: true), {'c'}); // no anchor yet: a plain click
    expect(click({'a'}, 'c', anchor: 'x', range: true), {'c'}); // an anchor no longer listed
  });
}
