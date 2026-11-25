// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'dart:convert';
import 'dart:typed_data';

import 'package:dio/dio.dart';
import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_app/src/ai/setup/recipes.dart';
import 'package:sfm_app/src/router.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../support/harness.dart';

/// The fake's answers, but the first model discovery fails as a runtime not started yet would.
class _FirstDiscoveryFails implements HttpClientAdapter {
  _FirstDiscoveryFails(this._inner);

  final HttpClientAdapter _inner;
  bool _failed = false;

  @override
  Future<ResponseBody> fetch(
    RequestOptions options,
    Stream<Uint8List>? requestStream,
    Future<void>? cancelFuture,
  ) async {
    if (!_failed && options.path.endsWith('/discover')) {
      _failed = true;
      return ResponseBody.fromString(
        jsonEncode({
          'type': 'about:blank',
          'title': 'Bad Gateway',
          'status': 502,
          'code': 'discovery_failed',
          'detail': 'connection refused',
          'request_id': 'r1',
        }),
        502,
        headers: {
          Headers.contentTypeHeader: ['application/problem+json'],
        },
      );
    }
    return _inner.fetch(options, requestStream, cancelFuture);
  }

  @override
  void close({bool force = false}) => _inner.close(force: force);
}

void main() {
  late AppHarness h;

  Future<void> open(WidgetTester tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    await h.pump(tester, location: '/admin/ai/setup', size: const Size(1440, 1400));
  }

  Future<void> tapKey(WidgetTester tester, String key) async {
    await tester.ensureVisible(find.byKey(Key(key)));
    await tester.tap(find.byKey(Key(key)));
    await tester.pumpAndSettle();
  }

  Future<void> confirmExternal(WidgetTester tester, {bool budgets = false}) async {
    if (budgets) {
      for (final role in SfmAiRole.values) {
        await tester.ensureVisible(find.byKey(Key('budget.${role.name}.mode')));
        await tester.tap(
          find.descendant(
            of: find.byKey(Key('budget.${role.name}.mode')),
            matching: find.text('No limit'),
          ),
        );
        await tester.pump();
      }
    }
    await tester.tap(find.byKey(const Key('confirm.understood')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('confirm.accept')));
    await tester.pumpAndSettle();
  }

  testWidgets(
    'the cloud recipe: key, confirmation with budgets, models found, functions bound and tested',
    (tester) async {
      await open(tester);
      expect(find.text('Step 1 of 4'), findsOneWidget);
      await tapKey(tester, 'wizard.recipe.cloud_only');
      await tapKey(tester, 'wizard.next');
      await tester.enterText(find.byKey(const Key('wizard.slot.0.key')), 'sk-test');
      await tapKey(tester, 'wizard.slot.0.connect');
      expect(find.text('Send data to OpenRouter?'), findsOneWidget);
      await confirmExternal(tester, budgets: true);
      expect(find.text('Connected'), findsOneWidget);
      await tapKey(tester, 'wizard.next');
      expect(find.text('Step 3 of 4'), findsOneWidget);
      expect(
        find.descendant(
          of: find.byKey(const Key('wizard.role.chat')),
          matching: find.text('qwen/qwen3.8-27b'),
        ),
        findsOneWidget,
      );
      expect(
        find.descendant(
          of: find.byKey(const Key('wizard.role.rerank')),
          matching: find.text('cohere/rerank-v3.5'),
        ),
        findsOneWidget,
      );
      await tapKey(tester, 'wizard.bind');
      for (var i = 0; i < 5; i++) {
        expect(find.text('Send data to OpenRouter?'), findsOneWidget);
        await confirmExternal(tester);
      }
      for (final role in SfmAiRole.values) {
        expect(
          find.descendant(
            of: find.byKey(Key('wizard.role.${role.name}.state')),
            matching: find.widgetWithText(SfmStatusBadge, 'Tested in 0.1 s'),
          ),
          findsOneWidget,
        );
      }
      await tapKey(tester, 'wizard.next');
      expect(find.text('Step 4 of 4'), findsOneWidget);
      // Searches understood by an external text model leave the network, and it says so.
      await tester.tap(
        find.descendant(of: find.byKey(const Key('wizard.qu')), matching: find.text('On')),
      );
      await tester.pumpAndSettle();
      expect(
        find.text('The text model is external: searches will leave your network.'),
        findsOneWidget,
      );
      await tapKey(tester, 'wizard.finish');
      expect(h.locationOf(tester), '/admin/ai');
      expect((await tester.runAsync(() => h.api().ai.connections()))!.single.hasCredential, isTrue);
      final status = (await tester.runAsync(() => h.api().ai.status()))!;
      expect(
        status.roles.every((r) => r.bound && r.available && r.locality.toString() == 'external'),
        isTrue,
      );
      expect((await tester.runAsync(() => h.api().ai.models()))!.map((m) => m.name).toSet(), {
        'qwen/qwen3.8-27b',
        'qwen/qwen3-embedding-8b',
        'cohere/rerank-v3.5',
        'openai/whisper-large-v3',
      });
    },
  );

  testWidgets(
    'the local reference recipe binds every function without asking about external providers',
    (tester) async {
      await open(tester);
      await tapKey(tester, 'wizard.recipe.reference');
      await tapKey(tester, 'wizard.next');
      expect(
        tester.widget<TextField>(find.byKey(const Key('wizard.slot.1.url'))).controller!.text,
        'http://localhost:8001/v1',
      );
      for (var n = 0; n < 4; n++) {
        await tapKey(tester, 'wizard.slot.$n.connect');
      }
      expect(find.text('Send data to OpenRouter?'), findsNothing);
      await tapKey(tester, 'wizard.next');
      await tapKey(tester, 'wizard.bind');
      expect(find.byKey(const Key('confirm.accept')), findsNothing);
      final status = (await tester.runAsync(() => h.api().ai.status()))!;
      expect(status.roles.every((r) => r.bound && r.locality.toString() == 'local'), isTrue);
      expect((await tester.runAsync(() => h.api().ai.connections()))!.map((c) => c.name), [
        'vLLM · chat+vision',
        'vLLM · embed',
        'vLLM · rerank',
        'vLLM · asr',
      ]);
    },
  );

  testWidgets('a failed test shows on its function, and another model can be tried', (
    tester,
  ) async {
    await open(tester);
    h.server.failingModels.add('Qwen/Qwen3-Reranker-8B');
    await tapKey(tester, 'wizard.recipe.reference');
    await tapKey(tester, 'wizard.next');
    for (var n = 0; n < 4; n++) {
      await tapKey(tester, 'wizard.slot.$n.connect');
    }
    await tapKey(tester, 'wizard.next');
    await tapKey(tester, 'wizard.bind');
    expect(find.text('The model failed the capability test: fake probe failure'), findsOneWidget);
    await tester.tap(
      find.descendant(
        of: find.byKey(const Key('wizard.role.rerank')),
        matching: find.byType(DropdownMenu<String>),
      ),
    );
    await tester.pumpAndSettle();
    await tester.tap(find.text('Qwen/Qwen3.8-27B').last);
    await tester.pumpAndSettle();
    await tapKey(tester, 'wizard.role.rerank.retry');
    final tested = tester.widget<SfmStatusBadge>(
      find.descendant(
        of: find.byKey(const Key('wizard.role.rerank.state')),
        matching: find.widgetWithText(SfmStatusBadge, 'Tested in 0.1 s'),
      ),
    );
    expect((tested.tone, tested.icon), (SfmTone.success, Icons.check));
  });

  testWidgets('the no-AI recipe finishes without touching the server', (tester) async {
    await open(tester);
    await tapKey(tester, 'wizard.recipe.none');
    await tapKey(tester, 'wizard.next');
    expect(find.textContaining('A plain file manager.'), findsWidgets);
    await tapKey(tester, 'wizard.finish');
    expect(h.locationOf(tester), '/admin/ai');
    expect(
      h.server.requests.where((r) => r.method != 'GET' && r.uri.path.startsWith('/v1/admin/ai/')),
      isEmpty,
    );
  });

  testWidgets('recipes offer only the presets the server has', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    h.server.aiPresets = [
      for (final p in fakeAiPresets)
        if (p['id'] != 'openrouter') p,
    ];
    await h.pump(tester, location: '/admin/ai/setup', size: const Size(1440, 1400));
    expect(
      find.descendant(
        of: find.byKey(const Key('wizard.recipe.cloud_only')),
        matching: find.text('This server has none of the providers of this recipe.'),
      ),
      findsOneWidget,
    );
    await tester.tap(find.byKey(const Key('wizard.recipe.cloud_only')));
    await tester.pumpAndSettle();
    expect(tester.widget<FilledButton>(find.byKey(const Key('wizard.next'))).onPressed, isNull);
    expect(
      tester
          .widget<ListTile>(
            find.descendant(
              of: find.byKey(const Key('wizard.recipe.cloud_only')),
              matching: find.byType(ListTile),
            ),
          )
          .enabled,
      isFalse,
    );
  });

  test('pickModel prefers a model that lists the function and matches a hint', () {
    const models = [
      SfmAiDiscoveredModel(
        name: 'Qwen/Qwen3-Embedding-8B',
        roles: {SfmAiRole.embed},
        family: 'qwen3-embedding-8b',
        registered: false,
      ),
      SfmAiDiscoveredModel(
        name: 'Qwen/Qwen3.8-27B',
        roles: {SfmAiRole.chat, SfmAiRole.vision},
        family: 'qwen3.8-27b',
        registered: false,
      ),
      SfmAiDiscoveredModel(
        name: 'other-chat',
        roles: {SfmAiRole.chat},
        family: '',
        registered: false,
      ),
    ];
    expect(pickModel(SfmAiRole.chat, models, ['qwen3.8']), 'Qwen/Qwen3.8-27B');
    expect(pickModel(SfmAiRole.chat, models, ['nothing']), 'Qwen/Qwen3.8-27B');
    expect(pickModel(SfmAiRole.rerank, models, ['reranker']), isNull);
    expect(slotBaseUrl('http://localhost:8000/v1', 8002), 'http://localhost:8002/v1');
    expect(slotBaseUrl('https://openrouter.ai/api/v1', null), 'https://openrouter.ai/api/v1');
  });

  test('the recipes, their connections and ports', () {
    expect(
      [for (final r in aiRecipes) r.id],
      ['reference', 'single_machine', 'cloud_only', 'hybrid', 'none', 'custom'],
    );
    final reference = aiRecipes.first;
    expect([for (final s in reference.slots) s.port], [8000, 8001, 8002, 8003]);
    expect([for (final s in reference.slots) s.presets.first], ['vllm', 'vllm', 'vllm', 'vllm']);
    final hybrid = aiRecipes[3];
    expect(hybrid.slots.last.roles, {SfmAiRole.chat, SfmAiRole.vision, SfmAiRole.asr});
    expect(aiRecipes[2].slots.single.roles, SfmAiRole.values.toSet());
    const models = [
      SfmAiDiscoveredModel(
        name: 'qwen3.5:9b',
        roles: {SfmAiRole.chat},
        family: '',
        registered: false,
      ),
    ];
    expect(pickModel(SfmAiRole.rerank, models, ['qwen']), 'qwen3.5:9b'); // by the hint alone
    const twoChats = [
      SfmAiDiscoveredModel(
        name: 'other-chat',
        roles: {SfmAiRole.chat},
        family: '',
        registered: false,
      ),
      SfmAiDiscoveredModel(
        name: 'Qwen/Qwen3.8-27B',
        roles: {SfmAiRole.chat},
        family: '',
        registered: false,
      ),
    ];
    expect(pickModel(SfmAiRole.chat, twoChats, ['qwen3.8']), 'Qwen/Qwen3.8-27B'); // the hint first
  });

  testWidgets('a skipped connection leaves its functions out, and Back returns a step', (
    tester,
  ) async {
    await open(tester);
    await tapKey(tester, 'wizard.recipe.reference');
    await tapKey(tester, 'wizard.next');
    expect(tester.widget<FilledButton>(find.byKey(const Key('wizard.next'))).onPressed, isNull);
    for (var n = 0; n < 3; n++) {
      await tapKey(tester, 'wizard.slot.$n.connect');
    }
    await tapKey(tester, 'wizard.slot.3.skip');
    await tapKey(tester, 'wizard.next');
    expect(find.byKey(const Key('wizard.role.asr')), findsNothing);
    expect(find.byKey(const Key('wizard.role.rerank')), findsOneWidget);
    await tapKey(tester, 'wizard.back');
    expect(find.text('Step 2 of 4'), findsOneWidget);
  });

  testWidgets('a runtime that does not list its models takes a typed name, with a suggestion', (
    tester,
  ) async {
    await open(tester);
    await tapKey(tester, 'wizard.recipe.single_machine');
    await tapKey(tester, 'wizard.next');
    await tapKey(tester, 'wizard.slot.0.connect');
    await tapKey(tester, 'wizard.slot.1.connect');
    await tapKey(tester, 'wizard.next');
    final typed = find.descendant(
      of: find.byKey(const Key('wizard.role.asr')),
      matching: find.byType(TextField),
    );
    expect(tester.widget<TextField>(typed).controller!.text, 'ggml-large-v3-turbo');
    expect(
      find.descendant(
        of: find.byKey(const Key('wizard.role.rerank')),
        matching: find.text('qwen3.5:9b'),
      ),
      findsOneWidget,
    );
    await tapKey(tester, 'wizard.bind');
    final asr = (await tester.runAsync(() => h.api().ai.status()))!.roles[2];
    expect((asr.bound, asr.model), (true, 'ggml-large-v3-turbo'));
  });

  testWidgets('the custom recipe adds connections of any preset', (tester) async {
    await open(tester);
    await tapKey(tester, 'wizard.recipe.custom');
    await tapKey(tester, 'wizard.next');
    expect(tester.widget<FilledButton>(find.byKey(const Key('wizard.next'))).onPressed, isNull);
    await tapKey(tester, 'wizard.add');
    await tester.tap(find.byKey(const Key('connection.preset')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('vLLM').last);
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('connection.save')));
    await tester.pumpAndSettle();
    expect(find.text('Connected'), findsOneWidget);
    await tapKey(tester, 'wizard.next');
    expect(find.byKey(const Key('wizard.role.embed')), findsOneWidget);
  });

  testWidgets('the review sets how searches are understood', (tester) async {
    await open(tester);
    await tapKey(tester, 'wizard.recipe.reference');
    await tapKey(tester, 'wizard.next');
    for (var n = 0; n < 4; n++) {
      await tapKey(tester, 'wizard.slot.$n.skip');
    }
    await tapKey(tester, 'wizard.next');
    await tapKey(tester, 'wizard.next');
    expect(find.text('Step 4 of 4'), findsOneWidget);
    await tester.tap(
      find.descendant(of: find.byKey(const Key('wizard.qu')), matching: find.text('Off')),
    );
    await tester.pumpAndSettle();
    final settings = (await tester.runAsync(() => h.api().ai.settings()))!;
    expect(settings.queryUnderstanding.toString(), 'off');
    expect(find.text('Now: off'), findsOneWidget);
  });

  testWidgets('a connection whose models could not be listed is tried again', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    h.adapter = _FirstDiscoveryFails(h.server.adapter());
    await h.pump(tester, location: '/admin/ai/setup', size: const Size(1440, 1400));
    await tapKey(tester, 'wizard.recipe.reference');
    await tapKey(tester, 'wizard.next');
    // The runtime of the first slot is not up yet: listing its models fails.
    await tapKey(tester, 'wizard.slot.0.connect');
    expect(find.text('The provider did not answer with its models.'), findsOneWidget);
    expect(find.text('Connected'), findsNothing);
    await tester.pump(const Duration(seconds: 5)); // the notice goes
    await tester.pumpAndSettle();
    // Once it is up, Connect again lists them.
    await tapKey(tester, 'wizard.slot.0.connect');
    expect(find.text('Connected'), findsOneWidget);
    final connections = (await tester.runAsync(() => h.api().ai.connections()))!;
    expect(connections.map((c) => c.name), ['vLLM · chat+vision']);
  });

  testWidgets('the assistant run again uses the connections it made', (tester) async {
    await open(tester);
    await tapKey(tester, 'wizard.recipe.reference');
    await tapKey(tester, 'wizard.next');
    await tapKey(tester, 'wizard.slot.0.connect');
    // Left midway, and started again from the AI page.
    tester.container().read(routerProvider).go('/admin/ai');
    await tester.pumpAndSettle();
    await tapKey(tester, 'ai.setup');
    await tapKey(tester, 'wizard.recipe.reference');
    await tapKey(tester, 'wizard.next');
    await tapKey(tester, 'wizard.slot.0.connect');
    expect(find.text('Connected'), findsOneWidget);
    final connections = (await tester.runAsync(() => h.api().ai.connections()))!;
    expect(connections.map((c) => c.name), ['vLLM · chat+vision']);
  });

  testWidgets('a name another connection has is numbered', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    await tester.runAsync(
      () => h.api().ai.createConnection(
        ApiAiConnectionCreate(
          name: 'vLLM · chat+vision',
          preset: 'vllm',
          baseUrl: 'http://192.168.1.50:8000/v1',
        ),
      ),
    );
    await h.pump(tester, location: '/admin/ai/setup', size: const Size(1440, 1400));
    await tapKey(tester, 'wizard.recipe.reference');
    await tapKey(tester, 'wizard.next');
    await tapKey(tester, 'wizard.slot.0.connect');
    expect(find.text('Connected'), findsOneWidget);
    final connections = (await tester.runAsync(() => h.api().ai.connections()))!;
    expect(connections.map((c) => c.name).toSet(), {
      'vLLM · chat+vision',
      'vLLM · chat+vision (2)',
    });
  });

  testWidgets('a change of query understanding that fails in the review says why', (tester) async {
    await open(tester);
    await tapKey(tester, 'wizard.recipe.reference');
    await tapKey(tester, 'wizard.next');
    for (var n = 0; n < 4; n++) {
      await tapKey(tester, 'wizard.slot.$n.connect');
    }
    await tapKey(tester, 'wizard.next');
    await tapKey(tester, 'wizard.bind');
    await tapKey(tester, 'wizard.next');
    expect(find.text('Step 4 of 4'), findsOneWidget);
    h.server.dropNext('PUT', '/v1/admin/ai/settings');
    await tester.tap(
      find.descendant(of: find.byKey(const Key('wizard.qu')), matching: find.text('On')),
    );
    await tester.pumpAndSettle();
    expect(find.byType(SnackBar), findsOneWidget);
  });

  testWidgets('an external connection tried again is not confirmed a second time', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    h.adapter = _FirstDiscoveryFails(h.server.adapter());
    await h.pump(tester, location: '/admin/ai/setup', size: const Size(1440, 1400));
    await tapKey(tester, 'wizard.recipe.cloud_only');
    await tapKey(tester, 'wizard.next');
    await tester.enterText(find.byKey(const Key('wizard.slot.0.key')), 'sk-test');
    await tapKey(tester, 'wizard.slot.0.connect');
    await confirmExternal(tester, budgets: true);
    expect(find.text('The provider did not answer with its models.'), findsOneWidget);
    await tester.pump(const Duration(seconds: 5)); // the notice goes
    await tester.pumpAndSettle();
    // Tried again as it is, without the key typed again.
    await tester.enterText(find.byKey(const Key('wizard.slot.0.key')), '');
    await tapKey(tester, 'wizard.slot.0.connect');
    expect(find.text('Send data to OpenRouter?'), findsNothing);
    expect(find.text('Connected'), findsOneWidget);
  });
}
