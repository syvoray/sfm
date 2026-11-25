// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_ui/gallery.dart';
import 'package:sfm_ui/sfm_ui.dart';

void main() {
  for (final (name, theme) in [('light', SfmTheme.light()), ('dark', SfmTheme.dark())]) {
    testWidgets('gallery in the $name theme', (tester) async {
      tester.view.physicalSize = const Size(1200, 2300);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      await tester.pumpWidget(
        MaterialApp(debugShowCheckedModeBanner: false, theme: theme, home: const SfmGallery()),
      );
      await tester.pump(); // the busy badge spins forever, so pumpAndSettle would never return
      await expectLater(find.byType(SfmGallery), matchesGoldenFile('goldens/gallery_$name.png'));
    });
  }
}
