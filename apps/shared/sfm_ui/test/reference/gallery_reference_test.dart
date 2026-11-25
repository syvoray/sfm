// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// The gallery with real fonts in both themes: written by make apps-reference-images, never
/// compared (apps-test leaves the reference tag out).
@Tags(['reference'])
library;

import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_ui/gallery.dart';
import 'package:sfm_ui/sfm_ui.dart';
import 'package:sfm_ui/testing.dart';

void main() {
  setUpAll(loadReferenceFonts);

  for (final (name, theme) in [('light', SfmTheme.light()), ('dark', SfmTheme.dark())]) {
    testWidgets('gallery in the $name theme, real fonts', (tester) async {
      tester.view.physicalSize = const Size(1200, 2300);
      tester.view.devicePixelRatio = 1;
      addTearDown(tester.view.reset);
      // Real shadows from the first frame: flutter_test draws them as solid outlines so that
      // compared images stay stable, and these are looked at, not compared. The default comes
      // back before the test ends, as the binding checks.
      debugDisableShadows = false;
      try {
        await tester.pumpWidget(
          MaterialApp(debugShowCheckedModeBanner: false, theme: theme, home: const SfmGallery()),
        );
        await tester.pump(); // the busy badge spins forever, so pumpAndSettle would never return
        await expectLater(find.byType(SfmGallery), matchesGoldenFile('gallery_$name.png'));
      } finally {
        debugDisableShadows = true;
      }
    });
  }
}
