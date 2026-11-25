// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

/// The main screens with real fonts, in Portuguese, over a sample collection: written by make
/// apps-reference-images, never compared (apps-test leaves the reference tag out). They are what
/// the owner reacts to about the visual identity (spec §14.2).
@Tags(['reference'])
library;

import 'package:flutter/rendering.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_app/sfm_app.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/testing.dart';

import '../support/harness.dart';

const _phone = Size(390, 844);
const _desktop = Size(1440, 900);

/// A harness in Portuguese with the theme asked for; signed in, with the sample collection.
Future<AppHarness> _app(
  WidgetTester tester, {
  bool dark = false,
  bool grid = false,
  bool signedIn = true,
}) async {
  final h = await AppHarness.create(tester, signedIn: signedIn);
  if (signedIn) {
    final me = h.account!;
    for (final folder in ['Documentos', 'Fotos', 'Trabalho']) {
      h.server.seedFolder(me, me.rootId, folder);
    }
    h.server.seedFile(me, me.rootId, 'contrato-aluguel.pdf', [
      37,
      80,
      68,
      70,
    ], mime: 'application/pdf');
    h.server.seedFile(
      me,
      me.rootId,
      'reuniao-12-11.m4a',
      [0, 0, 0, 32],
      mime: 'audio/mp4',
      pipeline: {
        'version_id': 'v',
        'status': 'processing',
        'stages': {
          'probe': {'state': 'running', 'updated_at': '2026-11-22T12:00:00Z'},
        },
      },
    );
    h.server.seedFile(me, me.rootId, 'vistoria.mp4', [0, 0, 0, 24], mime: 'video/mp4');
    h.server.seedFile(me, me.rootId, 'notas.md', '# Notas\n'.codeUnits, mime: 'text/markdown');
  }
  await tester.runAsync(() async {
    await h.cache.putSetting('settings.locale', 'pt');
    await h.cache.putSetting('settings.theme', dark ? 'dark' : 'light');
    if (grid) {
      await h.cache.putSetting('browse.view', 'grid');
    }
  });
  return h;
}

Future<void> _shot(WidgetTester tester, String name) =>
    expectLater(find.byType(SfmApp), matchesGoldenFile('$name.png'));

/// A reference test with real shadows from its first frame: flutter_test draws them as solid
/// outlines so that compared images stay stable, and these are looked at, not compared. The
/// default comes back before the test ends, as the binding checks.
void _reference(String description, Future<void> Function(WidgetTester tester) body) =>
    testWidgets(description, (tester) async {
      debugDisableShadows = false;
      try {
        await body(tester);
      } finally {
        debugDisableShadows = true;
      }
    });

void main() {
  setUpAll(loadReferenceFonts);

  for (final dark in [false, true]) {
    final theme = dark ? 'dark' : 'light';
    _reference('home on a phone, $theme', (tester) async {
      final h = await _app(tester, dark: dark);
      await h.pump(tester, size: _phone);
      await _shot(tester, 'home_phone_$theme');
    });

    _reference('file details on a desktop, $theme', (tester) async {
      final h = await _app(tester, dark: dark);
      final contract = h.server.nodeAt(h.account!, '/contrato-aluguel.pdf')!;
      await h.pump(tester, location: '/file/${contract.id}?tab=details', size: _desktop);
      await _shot(tester, 'file_details_desktop_$theme');
    });
  }

  _reference('the browser on a phone', (tester) async {
    final h = await _app(tester);
    await h.pump(tester, location: '/browse/root', size: _phone);
    await _shot(tester, 'browse_phone_light');
  });

  _reference('the browser as a grid on a desktop', (tester) async {
    final h = await _app(tester, grid: true);
    await h.pump(tester, location: '/browse/root', size: _desktop);
    await _shot(tester, 'browse_grid_desktop_light');
  });

  _reference('connecting over plain HTTP on a phone', (tester) async {
    final h = await _app(tester, signedIn: false);
    await h.pump(tester, location: '/connect', size: _phone);
    await tester.tap(find.text('HTTP'));
    await tester.pumpAndSettle();
    await _shot(tester, 'connect_http_phone_light');
  });

  _reference('signing in on a phone, dark', (tester) async {
    final h = await _app(tester, dark: true, signedIn: false);
    h.server.seedAdmin();
    await tester.runAsync(
      () => h.cache.saveServer(
        ServerRecord(
          id: 'server-1',
          baseUrl: h.baseUrl,
          name: h.baseUrl.host,
          lastUsedAt: h.server.now,
          current: true,
        ),
      ),
    );
    await h.pump(tester, location: '/login', size: _phone);
    await _shot(tester, 'login_phone_dark');
  });
}
