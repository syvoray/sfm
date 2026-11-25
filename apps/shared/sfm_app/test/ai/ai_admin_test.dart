// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:material_ui/material_ui.dart';
import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_app/src/ai/admin/ai_admin_screen.dart';
import 'package:sfm_app/src/ai/admin/confirm_dialogs.dart';
import 'package:sfm_app/src/l10n/sfm_localizations.dart';
import 'package:sfm_app/src/screens/error_messages.dart';
import 'package:sfm_core/sfm_core.dart';
import 'package:sfm_ui/sfm_ui.dart';

import '../support/harness.dart';

void main() {
  late AppHarness h;
  Future<void> open(WidgetTester tester, {String location = '/admin/ai'}) async =>
      h.pump(tester, location: location, size: const Size(1440, 1200));

  Future<void> chooseModel(WidgetTester tester, SfmAiRole role, String model) async {
    await tester.tap(find.byKey(Key('ai.role.${role.name}.change')));
    await tester.pumpAndSettle();
    await tester.tap(find.text(model).last);
    await tester.pumpAndSettle();
  }

  /// A chat model on OpenRouter, whose connection is confirmed with [budget] for every function
  /// (no limit by default) unless [confirmed] is false.
  Future<ApiAiModel> externalModel({bool confirmed = true, ApiAiBudget? budget}) async {
    final api = h.api();
    final c = await api.ai.createConnection(
      ApiAiConnectionCreate(name: 'OpenRouter', preset: 'openrouter', apiKey: 'sk-test'),
    );
    final each = budget ?? ApiAiBudget(mode: ApiAiBudgetModeEnum.unlimited);
    if (confirmed) {
      await api.ai.updateConnection(
        c.id,
        ApiAiConnectionUpdate(
          confirmExternal: true,
          budgets: ApiAiBudgets(chat: each, vision: each, asr: each, embed: each, rerank: each),
        ),
      );
    }
    return api.ai.createModel(
      ApiAiModelCreate(connectionId: c.id, name: 'qwen/qwen3.8-27b', roles: [ApiAiRole.chat]),
    );
  }

  Future<ApiAiModel> localModel(String name, ApiAiRole role) async {
    final api = h.api();
    final c = await api.ai.createConnection(
      ApiAiConnectionCreate(
        name: 'vLLM $name',
        preset: 'vllm',
        baseUrl: 'http://192.168.1.30:8000/v1',
      ),
    );
    return api.ai.createModel(ApiAiModelCreate(connectionId: c.id, name: name, roles: [role]));
  }

  testWidgets('the functions show model, provider, state and test latency', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    h.server.bindAllRolesLocally();
    await open(tester);
    final chat = find.byKey(const Key('ai.role.chat'));
    expect(find.descendant(of: chat, matching: find.text('Local AI · fake-chat')), findsOneWidget);
    expect(find.descendant(of: chat, matching: find.text('Available')), findsOneWidget);
    final tested = tester.widget<SfmStatusBadge>(
      find.descendant(of: chat, matching: find.widgetWithText(SfmStatusBadge, 'Tested in 0.1 s')),
    );
    expect((tested.tone, tested.icon), (SfmTone.success, Icons.check));
    // The model lists the test of each function it was tested for.
    expect(find.widgetWithText(SfmStatusBadge, 'vision: Tested in 0.1 s'), findsOneWidget);
  });

  testWidgets('binding to an external model asks first, and cancelling binds nothing', (
    tester,
  ) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    await tester.runAsync(externalModel);
    await open(tester);
    await chooseModel(tester, SfmAiRole.chat, 'qwen/qwen3.8-27b');
    expect(find.text('Send data to OpenRouter?'), findsOneWidget);
    expect(find.textContaining('the text of your files'), findsOneWidget);
    await tester.tap(find.text('Cancel').last);
    await tester.pumpAndSettle();
    expect((await tester.runAsync(() => h.api().ai.status()))!.roles.first.bound, isFalse);
    await chooseModel(tester, SfmAiRole.chat, 'qwen/qwen3.8-27b');
    expect(tester.widget<FilledButton>(find.byKey(const Key('confirm.accept'))).onPressed, isNull);
    await tester.tap(find.byKey(const Key('confirm.understood')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('confirm.accept')));
    await tester.pumpAndSettle();
    final chat = (await tester.runAsync(() => h.api().ai.status()))!.roles.first;
    expect((chat.bound, chat.locality.toString()), (true, 'external'));
  });

  testWidgets(
    'after a new chat model, reanalyzing files fetches the estimate, names the external provider '
    'and asks first',
    (tester) async {
      h = await AppHarness.create(tester, features: aiFeatures);
      h.server.seedFile(h.account!, h.account!.rootId, 'contrato.pdf', [
        1,
      ], mime: 'application/pdf');
      h.server.seedFile(h.account!, h.account!.rootId, 'foto.jpg', [1], mime: 'image/jpeg');
      await tester.runAsync(externalModel);
      await open(tester);
      expect(find.byKey(const Key('ai.reanalyzeBanner')), findsNothing);
      await chooseModel(tester, SfmAiRole.chat, 'qwen/qwen3.8-27b');
      await tester.tap(find.byKey(const Key('confirm.understood')));
      await tester.pump();
      await tester.tap(find.byKey(const Key('confirm.accept')));
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('ai.reanalyzeBanner')), findsOneWidget);
      for (final answer in ['Cancel', 'Start']) {
        await tester.tap(find.byKey(const Key('ai.reanalyze')));
        await tester.pumpAndSettle();
        expect(find.text('Reanalyze 2 files?'), findsOneWidget);
        expect(find.text('2 calls to the text model, about 4,000 input tokens.'), findsOneWidget);
        expect(
          find.text(
            'The text model is external: the content of these files will be sent to its provider.',
          ),
          findsOneWidget,
        );
        await tester.tap(find.text(answer).last);
        await tester.pumpAndSettle();
      }
      expect(
        h.server.requests
            .where((r) => r.uri.path == '/v1/admin/reanalyze')
            .map((r) => r.json())
            .toList(),
        [
          {'dry_run': true},
          {'dry_run': true},
          {'dry_run': false},
        ],
      );
      expect(h.server.reanalyzed, hasLength(2));
      expect(find.text('Reanalysis queued for 2 files.'), findsOneWidget);
    },
  );

  testWidgets('pending work is estimated and confirmed before binding', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    h.server.pendingCalls['embed'] = 3;
    await tester.runAsync(() => localModel('Qwen/Qwen3-Embedding-8B', ApiAiRole.embed));
    await open(tester);
    await chooseModel(tester, SfmAiRole.embed, 'Qwen/Qwen3-Embedding-8B');
    expect(find.text('Confirm the work this starts'), findsOneWidget);
    expect(find.text('3 calls'), findsOneWidget);
    expect(find.text('3,000 tokens'), findsOneWidget);
    expect(find.text('About US\$ 0.006'), findsOneWidget);
    await tester.tap(find.text('Start'));
    await tester.pumpAndSettle();
    expect((await tester.runAsync(() => h.api().ai.status()))!.roles[3].available, isTrue);
  });

  testWidgets('a failed capability test shows its error', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    h.server.failingModels.add('broken-chat');
    await tester.runAsync(() => localModel('broken-chat', ApiAiRole.chat));
    await open(tester);
    await chooseModel(tester, SfmAiRole.chat, 'broken-chat');
    expect(find.text('The model failed the capability test: fake probe failure'), findsOneWidget);
    expect((await tester.runAsync(() => h.api().ai.status()))!.roles.first.bound, isFalse);
  });

  testWidgets(
    'adding an external connection needs a budget for every function and the confirmation',
    (tester) async {
      h = await AppHarness.create(tester, features: aiFeatures);
      await open(tester);
      await tester.tap(find.byKey(const Key('ai.connection.add')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('connection.preset')));
      await tester.pumpAndSettle();
      await tester.tap(find.text('OpenRouter').last);
      await tester.pumpAndSettle();
      await tester.enterText(find.byKey(const Key('connection.key')), 'sk-test');
      await tester.tap(find.byKey(const Key('connection.save')));
      await tester.pumpAndSettle();
      expect(find.text('Send data to OpenRouter?'), findsOneWidget);
      await tester.tap(find.byKey(const Key('confirm.understood')));
      await tester.pump();
      expect(
        tester.widget<FilledButton>(find.byKey(const Key('confirm.accept'))).onPressed,
        isNull,
      );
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
      await tester.tap(find.byKey(const Key('confirm.accept')));
      await tester.pumpAndSettle();
      final c = (await tester.runAsync(() => h.api().ai.connections()))!.single;
      expect(
        (c.externalConfirmed, c.hasCredential, c.budgets.rerank!.mode.toString()),
        (true, true, 'unlimited'),
      );
    },
  );

  testWidgets('query understanding switches and says what it does', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    h.server.bindAllRolesLocally();
    await open(tester);
    expect(find.text('Now: on'), findsOneWidget);
    expect(
      find.text('The text model is external: searches will leave your network.'),
      findsNothing, // chat is local
    );
    await tester.tap(
      find.descendant(of: find.byKey(const Key('ai.qu')), matching: find.text('Off')),
    );
    await tester.pumpAndSettle();
    expect(find.text('Now: off'), findsOneWidget);
    expect(
      (await tester.runAsync(() => h.api().ai.settings()))!.queryUnderstanding.toString(),
      'off',
    );
  });

  testWidgets('models found on a connection are registered with their suggested functions', (
    tester,
  ) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    final c = (await tester.runAsync(
      () => h.api().ai.createConnection(
        ApiAiConnectionCreate(name: 'vLLM', preset: 'vllm', baseUrl: 'http://192.168.1.20:8000/v1'),
      ),
    ))!;
    await open(tester);
    await tester.tap(find.byKey(Key('ai.connection.${c.id}.menu')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Find models').last);
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('discovered.Qwen/Qwen3-Embedding-8B')));
    await tester.pumpAndSettle();
    final model = (await tester.runAsync(() => h.api().ai.models(connectionId: c.id)))!.single;
    expect(model.name, 'Qwen/Qwen3-Embedding-8B');
    expect(model.roles, [ApiAiRole.embed]);
  });

  testWidgets('removing a connection in use is refused with the reason', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    h.server.bindAllRolesLocally();
    final c = (await tester.runAsync(() => h.api().ai.connections()))!.single;
    await open(tester);
    await tester.tap(find.byKey(Key('ai.connection.${c.id}.menu')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Remove').last);
    await tester.pumpAndSettle();
    await tester.tap(find.text('Remove').last);
    await tester.pumpAndSettle();
    expect(
      find.text('A function uses a model of this connection. Choose another model first.'),
      findsOneWidget,
    );
  });

  testWidgets('a function can be tested now and left without a model', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    h.server.bindAllRolesLocally();
    await open(tester);
    await tester.tap(find.byKey(const Key('ai.role.asr.test')));
    await tester.pumpAndSettle();
    expect(find.text('Test passed in 0.1 s'), findsOneWidget);
    await tester.tap(find.byKey(const Key('ai.role.asr.unbind')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Leave without a model').last);
    await tester.pumpAndSettle();
    expect(
      find.descendant(of: find.byKey(const Key('ai.role.asr')), matching: find.text('Not set up')),
      findsOneWidget,
    );
  });

  testWidgets("usage shows today's budgets and the rows by day", (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    h.server.bindAllRolesLocally();
    final c = (await tester.runAsync(() => h.api().ai.connections()))!.single;
    final chat = (await tester.runAsync(() => h.api().ai.models()))!
        .firstWhere((m) => m.name == 'fake-chat');
    h.server.setAiUsage(
      items: [
        {
          'day': '2026-11-22',
          'connection_id': c.id,
          'model_id': chat.id,
          'role': 'chat',
          'background': true,
          'requests': 4,
          'input_tokens': 1200,
          'output_tokens': 300,
          'audio_seconds': 0.0,
          'documents': 0,
          'estimated_cost': 0.0,
        },
      ],
      budgets: [
        {
          'connection_id': c.id,
          'role': 'chat',
          'mode': 'units',
          'limit': 1000000.0,
          'used': 250000.0,
          'exhausted': false,
        },
        {
          'connection_id': c.id,
          'role': 'asr',
          'mode': 'cost',
          'limit': 1.0,
          'used': 1.0,
          'exhausted': true,
        },
      ],
    );
    await open(tester, location: '/admin/usage');
    expect(find.text('250,000 of 1,000,000'), findsOneWidget);
    expect(find.text('Used up: background work waits until tomorrow.'), findsOneWidget);
    expect(find.text('4 requests'), findsOneWidget);
    expect(find.text('1,200 in · 300 out'), findsOneWidget);
    final get = h.server.requests.lastWhere((r) => r.uri.path == '/v1/admin/ai/usage');
    expect(
      (get.uri.queryParameters['from'], get.uri.queryParameters['to']),
      ('2026-10-24', '2026-11-22'),
    );
  });

  test('admin errors, seconds and costs have their words and forms', () {
    final en = lookupSfmLocalizations(const Locale('en'));
    SfmApiException problem(String code, [String? detail]) =>
        SfmApiException(SfmErrorKind.invalid, status: 422, code: code, detail: detail);
    expect(
      [
        for (final error in [
          problem('probe_failed', 'no JSON'),
          problem('external_denied'),
          problem('budget_required'),
          problem('connection_in_use'),
          problem('model_in_use'),
          problem('discovery_unsupported'),
          problem('discovery_failed'),
        ])
          aiAdminErrorText(en, error),
      ],
      [
        'The model failed the capability test: no JSON',
        'This server only allows local AI.',
        'Set a budget for every function of this provider.',
        'A function uses a model of this connection. Choose another model first.',
        'A function uses this model. Choose another model first.',
        'This provider does not list its models: type the name.',
        'The provider did not answer with its models.',
      ],
    );
    expect(aiAdminErrorText(en, problem('other')), messageForError(en, problem('other')));
    expect(
      (formatSeconds(const Duration(milliseconds: 1250), 'en'), formatCost(1234.5, 'pt')),
      ('1.3', '1.234,50'),
    );
  });

  testWidgets('an estimate in seconds of audio, of unknown cost and over budget; Cancel says no', (
    tester,
  ) async {
    late BuildContext context;
    await tester.pumpWidget(
      MaterialApp(
        localizationsDelegates: [
          SfmLocalizations.delegate,
          ...GlobalMaterialLocalizations.delegates,
        ],
        home: Scaffold(
          body: Builder(
            builder: (c) => SizedBox.expand(
              child: Builder(
                builder: (cc) {
                  context = cc;
                  return const SizedBox.shrink();
                },
              ),
            ),
          ),
        ),
      ),
    );
    final answer = confirmEstimate(
      context,
      calls: 2,
      units: 90,
      unit: SfmAiUnit.audioSeconds,
      exceedsBudget: true,
    );
    await tester.pumpAndSettle();
    for (final text in [
      '2 calls',
      '90 seconds of audio',
      "Cost unknown: the model's price is not known.",
      "This is more than today's budget allows; the rest waits until tomorrow.",
    ]) {
      expect(find.text(text), findsOneWidget, reason: text);
    }
    await tester.tap(find.text('Cancel'));
    await tester.pumpAndSettle();
    expect(await answer, isFalse);
  });

  testWidgets('a budget in units needs a positive limit before it is complete', (tester) async {
    final reported = <Map<SfmAiRole, SfmAiBudget>?>[];
    await tester.pumpWidget(
      MaterialApp(
        localizationsDelegates: [
          SfmLocalizations.delegate,
          ...GlobalMaterialLocalizations.delegates,
        ],
        home: Scaffold(
          body: BudgetEditor(roles: const [SfmAiRole.chat], onChanged: reported.add),
        ),
      ),
    );
    await tester.tap(find.text('Units'));
    await tester.pump();
    expect(reported.last, isNull);
    await tester.enterText(find.byKey(const Key('budget.chat.limit')), '0');
    expect(reported.last, isNull);
    await tester.enterText(find.byKey(const Key('budget.chat.limit')), '1500');
    expect(reported.last, {SfmAiRole.chat: const SfmAiBudget(SfmBudgetMode.units, limit: 1500)});
  });

  testWidgets(
    'the connection dialog takes the address from the preset and a key only when needed',
    (tester) async {
      h = await AppHarness.create(tester, features: aiFeatures);
      await open(tester);
      await tester.tap(find.byKey(const Key('ai.connection.add')));
      await tester.pumpAndSettle();
      await tester.tap(find.byKey(const Key('connection.preset')));
      await tester.pumpAndSettle();
      await tester.tap(find.text('whisper.cpp server').last);
      await tester.pumpAndSettle();
      final url = tester.widget<TextField>(find.byKey(const Key('connection.url'))).controller!;
      expect(
        (url.text, find.byKey(const Key('connection.key')).evaluate().length),
        ('http://localhost:8003', 0),
      );
      await tester.tap(find.byKey(const Key('connection.preset')));
      await tester.pumpAndSettle();
      await tester.tap(find.text('OpenRouter').last);
      await tester.pumpAndSettle();
      expect(find.byKey(const Key('connection.key')), findsOneWidget);
    },
  );

  testWidgets('editing a connection can remove its stored key', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    await tester.runAsync(externalModel);
    final c = (await tester.runAsync(() => h.api().ai.connections()))!.single;
    await open(tester);
    await tester.tap(find.byKey(Key('ai.connection.${c.id}.menu')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Edit').last);
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('connection.removeKey')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('connection.save')));
    await tester.pumpAndSettle();
    expect((await tester.runAsync(() => h.api().ai.connections()))!.single.hasCredential, isFalse);
  });

  testWidgets('a provider that does not list its models takes one by hand', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    final c = (await tester.runAsync(
      () => h.api().ai.createConnection(
        ApiAiConnectionCreate(
          name: 'whisper',
          preset: 'whispercpp',
          baseUrl: 'http://192.168.1.9:8003',
        ),
      ),
    ))!;
    await open(tester);
    await tester.tap(find.byKey(Key('ai.connection.${c.id}.menu')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Find models').last);
    await tester.pumpAndSettle();
    expect(find.text('This provider does not list its models: type the name.'), findsOneWidget);
    await tester.enterText(find.byKey(const Key('model.name')), 'large-v3');
    await tester.tap(find.byKey(const Key('model.role.asr')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('model.save')));
    await tester.pumpAndSettle();
    final model = (await tester.runAsync(() => h.api().ai.models(connectionId: c.id)))!.single;
    expect(model.name, 'large-v3');
    expect(model.roles, [ApiAiRole.asr]);
  });

  testWidgets('a failed test says why; a cancelled unbind leaves the model', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    h.server.bindAllRolesLocally();
    h.server.failingModels.add('fake-asr');
    await open(tester);
    await tester.tap(find.byKey(const Key('ai.role.asr.test')));
    await tester.pumpAndSettle();
    expect(find.textContaining('Test failed: '), findsOneWidget);
    final failed = tester.widget<SfmStatusBadge>(
      find.descendant(
        of: find.byKey(const Key('ai.role.asr')),
        matching: find.widgetWithText(SfmStatusBadge, 'Failed its test'),
      ),
    );
    expect((failed.tone, failed.icon), (SfmTone.danger, Icons.close));
    await tester.tap(find.byKey(const Key('ai.role.asr.unbind')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Cancel').last);
    await tester.pumpAndSettle();
    expect((await tester.runAsync(() => h.api().ai.status()))!.roles[2].bound, isTrue);
  });

  testWidgets('searches understood by an external text model are said to leave the network', (
    tester,
  ) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    final model = (await tester.runAsync(externalModel))!;
    await tester.runAsync(() async {
      await h.api().ai.bind(
        ApiAiRole.chat,
        ApiAiRoleBindingUpdate(modelId: model.id, confirmExternal: true),
      );
      await h.api().ai.updateSettings(ApiAiSettingsUpdateQueryUnderstandingEnum.on_);
    });
    await open(tester);
    expect(find.text('Now: on'), findsOneWidget);
    expect(
      find.text('The text model is external: searches will leave your network.'),
      findsOneWidget,
    );
  });

  testWidgets('with no file to reanalyze the flow says so and asks nothing', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    await tester.runAsync(() => localModel('local-chat', ApiAiRole.chat));
    await open(tester);
    await chooseModel(tester, SfmAiRole.chat, 'local-chat');
    await tester.tap(find.byKey(const Key('ai.reanalyze')));
    await tester.pumpAndSettle();
    expect(find.text('No file matches: there is nothing to reanalyze.'), findsOneWidget);
    expect(find.byKey(const Key('reanalyze.accept')), findsNothing);
  });

  testWidgets('usage: 7 days, budgets without a limit or in cost, audio, and an empty period', (
    tester,
  ) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    h.server.bindAllRolesLocally();
    final c = (await tester.runAsync(() => h.api().ai.connections()))!.single;
    final asr = (await tester.runAsync(() => h.api().ai.models()))!
        .firstWhere((m) => m.name == 'fake-asr');
    h.server.setAiUsage(
      items: [
        {
          'day': '2026-11-21',
          'connection_id': c.id,
          'model_id': asr.id,
          'role': 'asr',
          'background': false,
          'requests': 1,
          'input_tokens': 0,
          'output_tokens': 0,
          'audio_seconds': 42.0,
          'documents': 0,
          'estimated_cost': 0.0125,
        },
      ],
      budgets: [
        {
          'connection_id': c.id,
          'role': 'chat',
          'mode': 'unlimited',
          'used': 300.0,
          'exhausted': false,
        },
        {
          'connection_id': c.id,
          'role': 'vision',
          'mode': 'cost',
          'limit': 2.0,
          'used': 0.5,
          'exhausted': false,
        },
      ],
    );
    await open(tester, location: '/admin/usage');
    for (final text in [
      '300 · no limit',
      r'US$ 0.50 of US$ 2.00',
      '42.0 s of audio',
      r'US$ 0.0125',
      'interactive',
    ]) {
      expect(find.text(text), findsOneWidget, reason: text);
    }
    expect(find.text('Used up: background work waits until tomorrow.'), findsNothing);
    h.server.setAiUsage(items: const []);
    await tester.tap(find.text('7 days'));
    await tester.pumpAndSettle();
    final get = h.server.requests.lastWhere((r) => r.uri.path == '/v1/admin/ai/usage');
    expect(
      (get.uri.queryParameters['from'], get.uri.queryParameters['to']),
      ('2026-11-16', '2026-11-22'),
    );
    expect(find.text('No AI use in this period.'), findsOneWidget);
  });

  testWidgets('a local connection needs no confirmation, and a model for another function '
      'offers no reanalysis', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    await open(tester);
    await tester.tap(find.byKey(const Key('ai.connection.add')));
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('connection.preset')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Ollama').last);
    await tester.pumpAndSettle();
    await tester.tap(find.byKey(const Key('connection.save')));
    await tester.pumpAndSettle();
    expect(find.byKey(const Key('confirm.understood')), findsNothing);
    expect((await tester.runAsync(() => h.api().ai.connections()))!.single.name, 'Ollama');
    await tester.runAsync(() => localModel('Qwen/Qwen3-Embedding-8B', ApiAiRole.embed));
    tester.container().invalidate(aiModelsProvider);
    await tester.pumpAndSettle();
    await chooseModel(tester, SfmAiRole.embed, 'Qwen/Qwen3-Embedding-8B');
    expect(find.byKey(const Key('ai.reanalyzeBanner')), findsNothing);
  });

  testWidgets('binding a model of an external connection not confirmed yet confirms it first', (
    tester,
  ) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    await tester.runAsync(() => externalModel(confirmed: false));
    await open(tester);
    await chooseModel(tester, SfmAiRole.chat, 'qwen/qwen3.8-27b');
    // The connection's confirmation, with its budgets, covers the binding too.
    expect(find.text('Send data to OpenRouter?'), findsOneWidget);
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
    await tester.tap(find.byKey(const Key('confirm.understood')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('confirm.accept')));
    await tester.pumpAndSettle();
    expect(find.text('Send data to OpenRouter?'), findsNothing);
    final status = (await tester.runAsync(() => h.api().ai.status()))!;
    expect(status.roles.first.bound, isTrue);
  });

  testWidgets('a connection confirmed again keeps its budgets as chosen', (tester) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    final model = (await tester.runAsync(externalModel))!;
    await open(tester);
    // Another external address: the server asks for the confirmation again (spec §9.7).
    await tester.tap(find.byKey(Key('ai.connection.${model.connectionId}.menu')));
    await tester.pumpAndSettle();
    await tester.tap(find.text('Edit').last);
    await tester.pumpAndSettle();
    await tester.enterText(
      find.byKey(const Key('connection.url')),
      'https://gateway.example.com/api/v1',
    );
    await tester.tap(find.byKey(const Key('connection.save')));
    await tester.pumpAndSettle();
    expect(find.text('Send data to OpenRouter?'), findsOneWidget);
    await tester.tap(find.byKey(const Key('confirm.understood')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('confirm.accept')));
    await tester.pumpAndSettle();
    final connection = (await tester.runAsync(() => h.api().ai.connections()))!.single;
    expect(
      (connection.baseUrl, connection.externalConfirmed),
      ('https://gateway.example.com/api/v1', true),
    );
  });

  testWidgets('a budget in US dollars for a model without a price says what to change', (
    tester,
  ) async {
    h = await AppHarness.create(tester, features: aiFeatures);
    await tester.runAsync(
      () => externalModel(budget: ApiAiBudget(mode: ApiAiBudgetModeEnum.cost, limit: 1.0)),
    );
    await open(tester);
    await chooseModel(tester, SfmAiRole.chat, 'qwen/qwen3.8-27b');
    await tester.tap(find.byKey(const Key('confirm.understood')));
    await tester.pump();
    await tester.tap(find.byKey(const Key('confirm.accept')));
    await tester.pumpAndSettle();
    expect(
      find.text(
        "This function's daily budget is in US dollars, and the model has no price for it: "
        "set that budget in units, in the connection's Daily budgets.",
      ),
      findsOneWidget,
    );
  });

  testWidgets('daily limits are read and written as the language writes numbers', (tester) async {
    Map<SfmAiRole, SfmAiBudget>? reported;
    await tester.pumpWidget(
      MaterialApp(
        locale: const Locale('pt'),
        localizationsDelegates: [
          SfmLocalizations.delegate,
          ...GlobalMaterialLocalizations.delegates,
        ],
        supportedLocales: SfmLocalizations.supportedLocales,
        home: Scaffold(
          body: BudgetEditor(
            roles: const [SfmAiRole.chat, SfmAiRole.asr],
            initial: const {SfmAiRole.asr: SfmAiBudget(SfmBudgetMode.units, limit: 2500.5)},
            onChanged: (b) => reported = b,
          ),
        ),
      ),
    );
    expect(
      tester.widget<TextField>(find.byKey(const Key('budget.asr.limit'))).controller!.text,
      '2.500,5',
    );
    await tester.tap(
      find.descendant(
        of: find.byKey(const Key('budget.chat.mode')),
        matching: find.text('Unidades'),
      ),
    );
    await tester.pump();
    // A hundred thousand tokens a day, as it is written in Portuguese.
    await tester.enterText(find.byKey(const Key('budget.chat.limit')), '100.000');
    await tester.pump();
    expect((reported![SfmAiRole.chat]!.limit, reported![SfmAiRole.asr]!.limit), (100000, 2500.5));
    await tester.enterText(find.byKey(const Key('budget.chat.limit')), 'cem');
    await tester.pump();
    expect(reported, isNull);
  });

  test('budgets count as chosen when every function has one, a limited one with its limit', () {
    const roles = [SfmAiRole.chat, SfmAiRole.asr];
    const none = SfmAiBudget(SfmBudgetMode.unlimited);
    expect(BudgetEditor.complete(roles, const {SfmAiRole.chat: none}), isNull);
    expect(
      BudgetEditor.complete(roles, const {
        SfmAiRole.chat: none,
        SfmAiRole.asr: SfmAiBudget(SfmBudgetMode.units),
      }),
      isNull,
    );
    expect(
      BudgetEditor.complete(roles, const {
        SfmAiRole.chat: none,
        SfmAiRole.asr: SfmAiBudget(SfmBudgetMode.cost, limit: 2),
      }),
      hasLength(2),
    );
  });
}
