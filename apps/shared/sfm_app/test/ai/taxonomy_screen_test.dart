// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/testing.dart';

import '../support/harness.dart';

void main() {
  testWidgets('categories that cannot be read say so and can be read again', (tester) async {
    final h = await AppHarness.create(tester, features: aiFeatures);
    h.server.failNext('GET', '/v1/taxonomy', FakeResponse.problem(503, 'unavailable'));
    await h.pump(tester, location: '/admin/taxonomy', size: const Size(1440, 900));
    // The page must not stay blank with Add and Save disabled and nothing said.
    expect(find.text('Try again'), findsOneWidget);
  });

  for (final size in const [Size(390, 844), Size(320, 640)]) {
    testWidgets('a category label can be typed on a ${size.width.toInt()} px phone', (
      tester,
    ) async {
      final h = await AppHarness.create(tester, features: aiFeatures);
      await h.pump(tester, location: '/admin/taxonomy', size: size);
      final label = find.byKey(const Key('taxonomy.row.0.label'));
      expect(label, findsOneWidget);
      // "Tecnologia", "Referência": a label field must hold a word of ten letters or so.
      expect(tester.getSize(label).width, greaterThanOrEqualTo(120));
    });
  }
}
