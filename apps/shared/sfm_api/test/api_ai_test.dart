// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:sfm_api/sfm_api.dart';
import 'package:sfm_api/testing.dart';
import 'package:test/test.dart';

import 'support.dart';

void main() {
  late SfmFakeServer server;
  late SfmApi api;
  setUp(() async {
    server = SfmFakeServer()..seedAdmin();
    api = apiFor(server, MemoryTokenStore());
    await signIn(api);
  });
  tearDown(() async {
    api.close();
    await server.close();
  });

  ApiAiConnectionCreate connection(String name, String preset, String url, {String? key}) =>
      ApiAiConnectionCreate(name: name, preset: preset, baseUrl: url, apiKey: key);
  final unlimited = ApiAiBudget(mode: ApiAiBudgetModeEnum.unlimited);

  test('status lists the five roles, unbound until they are bound', () async {
    final before = await api.ai.status();
    expect(before.roles.map((r) => (r.role.toString(), r.bound, r.reason.toString())), [
      ('chat', false, 'not_configured'),
      ('vision', false, 'not_configured'),
      ('asr', false, 'not_configured'),
      ('embed', false, 'not_configured'),
      ('rerank', false, 'not_configured'),
    ]);
    server.bindAllRolesLocally();
    final after = await api.ai.status();
    expect(
      after.roles.every(
        (r) =>
            r.bound && r.available && r.locality.toString() == 'local' && r.provider == 'Local AI',
      ),
      isTrue,
    );
    expect((after.roles.first.model, after.queryUnderstanding), ('fake-chat', true));
  });

  test('a local connection: presets, discovery, registration, test, preview and binding', () async {
    expect((await api.ai.presets()).map((p) => p.id), [
      'vllm',
      'ollama',
      'whispercpp',
      'openrouter',
      'openai-compatible',
    ]);
    final c = await api.ai.createConnection(
      connection('vLLM', 'vllm', 'http://192.168.1.20:8000/v1'),
    );
    expect((c.locality.toString(), c.externalConfirmed, c.hasCredential), ('local', false, false));
    expect((await api.ai.discover(c.id)).map((m) => m.name), contains('Qwen/Qwen3.8-27B'));
    final m = await api.ai.createModel(
      ApiAiModelCreate(
        connectionId: c.id,
        name: 'Qwen/Qwen3.8-27B',
        roles: [ApiAiRole.chat, ApiAiRole.vision],
      ),
    );
    expect(
      (await api.ai.discover(c.id)).firstWhere((d) => d.name == 'Qwen/Qwen3.8-27B').registered,
      isTrue,
    );
    final probe = await api.ai.probe(m.id, ApiAiRole.chat);
    expect((probe.outcome.toString(), probe.latencyMs), ('passed', 120));
    final preview = await api.ai.preview(ApiAiRole.chat, m.id);
    expect(
      (preview.external_, preview.needsExternalConfirmation, preview.needsEstimateConfirmation),
      (false, false, false),
    );
    expect(preview.sends.map((s) => s.toString()), [
      'file_text',
      'notes',
      'questions_with_passages',
    ]);
    final bound = await api.ai.bind(ApiAiRole.chat, ApiAiRoleBindingUpdate(modelId: m.id));
    expect((bound.status.available, bound.modelId), (true, m.id));
    expect((await api.ai.roles()).map((b) => b.role), [
      ApiAiRole.chat,
      ApiAiRole.vision,
      ApiAiRole.asr,
      ApiAiRole.embed,
      ApiAiRole.rerank,
    ]);
  });

  test(
    'an external connection waits for a confirmation with a budget for every role of its preset',
    () async {
      final c = await api.ai.createConnection(
        connection('OpenRouter', 'openrouter', 'https://openrouter.ai/api/v1', key: 'sk-test'),
      );
      expect(
        (c.locality.toString(), c.externalConfirmed, c.hasCredential),
        ('external', false, true),
      );
      expect(c.toJson().toString(), isNot(contains('sk-test')));
      final m = await api.ai.createModel(
        ApiAiModelCreate(connectionId: c.id, name: 'qwen/qwen3.8-27b', roles: [ApiAiRole.chat]),
      );
      await expectLater(
        api.ai.bind(ApiAiRole.chat, ApiAiRoleBindingUpdate(modelId: m.id)),
        throwsA(apiError(SfmErrorKind.conflict, 'connection_not_confirmed')),
      );
      await expectLater(
        api.ai.updateConnection(
          c.id,
          ApiAiConnectionUpdate(confirmExternal: true, budgets: ApiAiBudgets(chat: unlimited)),
        ),
        throwsA(apiError(SfmErrorKind.invalid, 'budget_required')),
      );
      final confirmed = await api.ai.updateConnection(
        c.id,
        ApiAiConnectionUpdate(
          confirmExternal: true,
          budgets: ApiAiBudgets(
            chat: unlimited,
            vision: unlimited,
            asr: unlimited,
            embed: unlimited,
            rerank: unlimited,
          ),
        ),
      );
      expect(confirmed.externalConfirmed, isTrue);
      final preview = await api.ai.preview(ApiAiRole.chat, m.id);
      expect(
        (preview.external_, preview.needsExternalConfirmation, preview.provider),
        (true, true, 'OpenRouter'),
      );
      await expectLater(
        api.ai.bind(ApiAiRole.chat, ApiAiRoleBindingUpdate(modelId: m.id)),
        throwsA(apiError(SfmErrorKind.conflict, 'external_confirmation_required')),
      );
      expect(
        (await api.ai.bind(
          ApiAiRole.chat,
          ApiAiRoleBindingUpdate(modelId: m.id, confirmExternal: true),
        )).status.locality.toString(),
        'external',
      );
      expect(
        (await api.ai.updateConnection(
          c.id,
          ApiAiConnectionUpdate(baseUrl: 'https://other.example.com/v1'),
        )).externalConfirmed,
        isFalse,
      );
      expect((await api.ai.status()).roles.first.reason.toString(), 'needs_confirmation');
    },
  );

  test(
    'pending work needs confirm_estimate and a failing test refuses the binding with its error',
    () async {
      server.pendingCalls['embed'] = 3;
      server.failingModels.add('broken-rerank');
      final c = await api.ai.createConnection(
        connection('vLLM', 'vllm', 'http://10.0.0.5:8001/v1'),
      );
      final e = await api.ai.createModel(
        ApiAiModelCreate(
          connectionId: c.id,
          name: 'Qwen/Qwen3-Embedding-8B',
          roles: [ApiAiRole.embed],
        ),
      );
      final preview = await api.ai.preview(ApiAiRole.embed, e.id);
      expect(
        (
          preview.needsEstimateConfirmation,
          preview.estimate.calls,
          preview.estimate.unit.toString(),
        ),
        (true, 3, 'tokens'),
      );
      await expectLater(
        api.ai.bind(ApiAiRole.embed, ApiAiRoleBindingUpdate(modelId: e.id)),
        throwsA(apiError(SfmErrorKind.conflict, 'estimate_confirmation_required')),
      );
      expect(
        (await api.ai.bind(
          ApiAiRole.embed,
          ApiAiRoleBindingUpdate(modelId: e.id, confirmEstimate: true),
        )).status.available,
        isTrue,
      );
      final r = await api.ai.createModel(
        ApiAiModelCreate(connectionId: c.id, name: 'broken-rerank', roles: [ApiAiRole.rerank]),
      );
      await expectLater(
        api.ai.bind(ApiAiRole.rerank, ApiAiRoleBindingUpdate(modelId: r.id)),
        throwsA(
          isA<SfmApiException>().having((x) => (x.code, x.detail), 'problem', (
            'probe_failed',
            'fake probe failure',
          )),
        ),
      );
      final latest = (await api.ai.models(connectionId: c.id))
          .firstWhere((m) => m.id == r.id)
          .probes
          .single;
      expect(
        (latest.role, latest.outcome.toString(), latest.error),
        (ApiAiRole.rerank, 'failed', 'fake probe failure'),
      );
    },
  );

  test('a bound model whose latest test fails leaves its role unavailable', () async {
    server.bindAllRolesLocally();
    final rerank = (await api.ai.models()).firstWhere((m) => m.name == 'fake-rerank');
    server.failingModels.add('fake-rerank');
    expect((await api.ai.probe(rerank.id, ApiAiRole.rerank)).outcome.toString(), 'failed');
    final status = (await api.ai.status()).roles.last;
    expect(
      (status.bound, status.available, status.reason.toString()),
      (true, false, 'probe_failed'),
    );
  });

  test('a budget in US dollars needs a model with a price, at binding and on a change', () async {
    final c = await api.ai.createConnection(
      ApiAiConnectionCreate(
        name: 'OpenRouter',
        preset: 'openrouter',
        baseUrl: 'https://openrouter.ai/api/v1',
        apiKey: 'sk-test',
      ),
    );
    final dollars = ApiAiBudget(mode: ApiAiBudgetModeEnum.cost, limit: 1.0);
    await api.ai.updateConnection(
      c.id,
      ApiAiConnectionUpdate(
        confirmExternal: true,
        budgets: ApiAiBudgets(
          chat: dollars,
          vision: dollars,
          asr: dollars,
          embed: dollars,
          rerank: dollars,
        ),
      ),
    );
    final whisper = await api.ai.createModel(
      ApiAiModelCreate(connectionId: c.id, name: 'openai/whisper-large-v3', roles: [ApiAiRole.asr]),
    );
    await expectLater(
      api.ai.bind(
        ApiAiRole.asr,
        ApiAiRoleBindingUpdate(modelId: whisper.id, confirmExternal: true),
      ),
      throwsA(apiError(SfmErrorKind.invalid, 'price_unknown')),
    );
    server.pricedModels.add('openai/whisper-large-v3');
    await api.ai.bind(
      ApiAiRole.asr,
      ApiAiRoleBindingUpdate(modelId: whisper.id, confirmExternal: true),
    );
    server.pricedModels.clear();
    await expectLater(
      api.ai.updateConnection(c.id, ApiAiConnectionUpdate(budgets: ApiAiBudgets(asr: dollars))),
      throwsA(apiError(SfmErrorKind.invalid, 'price_unknown')),
    );
  });

  test('models and connections in use cannot be removed', () async {
    server.bindAllRolesLocally();
    final conn = (await api.ai.connections()).single;
    final embed = (await api.ai.models()).firstWhere((m) => m.name == 'fake-embed');
    await expectLater(
      api.ai.deleteModel(embed.id),
      throwsA(apiError(SfmErrorKind.conflict, 'model_in_use')),
    );
    await expectLater(
      api.ai.deleteConnection(conn.id),
      throwsA(apiError(SfmErrorKind.conflict, 'connection_in_use')),
    );
    await api.ai.unbind(ApiAiRole.embed);
    await api.ai.deleteModel(embed.id);
    expect((await api.ai.status()).roles[3].reason.toString(), 'not_configured');
  });

  test('usage goes out with plain dates and a reversed range is refused', () async {
    server.setAiUsage(
      items: [
        {
          'day': '2026-11-21',
          'connection_id': 'c1',
          'model_id': 'm1',
          'role': 'chat',
          'background': true,
          'requests': 4,
          'input_tokens': 1000,
          'output_tokens': 200,
          'audio_seconds': 0.0,
          'documents': 0,
          'estimated_cost': 0.0,
        },
      ],
    );
    final report = await api.ai.usage(
      from: DateTime.utc(2026, 11, 1),
      to: DateTime.utc(2026, 11, 22),
    );
    expect(report.items.single.requests, 4);
    final get = server.requests.lastWhere((r) => r.uri.path == '/v1/admin/ai/usage');
    expect(get.uri.queryParameters, {'from': '2026-11-01', 'to': '2026-11-22'});
    await expectLater(
      api.ai.usage(from: DateTime.utc(2026, 11, 30), to: DateTime.utc(2026, 11, 1)),
      throwsA(apiError(SfmErrorKind.invalid, 'invalid_range')),
    );
  });

  test('query understanding can be switched and the administration is for admins only', () async {
    expect((await api.ai.settings()).queryUnderstanding.toString(), 'auto');
    final off = await api.ai.updateSettings(ApiAiSettingsUpdateQueryUnderstandingEnum.off);
    expect((off.queryUnderstanding.toString(), off.queryUnderstandingEffective), ('off', false));
    server.seedUser(email: 'reader@example.com');
    final reader = apiFor(server, MemoryTokenStore());
    addTearDown(reader.close);
    await reader.auth.login(
      email: 'reader@example.com',
      password: SfmFakeServer.defaultPassword,
      deviceName: 'test',
      platform: ApiPlatform.linux,
    );
    expect((await reader.ai.status()).roles, hasLength(5));
    await expectLater(reader.ai.presets(), throwsA(apiError(SfmErrorKind.forbidden, 'forbidden')));
  });

  test('administration writes publish ai.status', () async {
    final stream = api.events()..start();
    addTearDown(stream.stop);
    await until(() => server.openEventStreams == 1);
    final next = stream.events.firstWhere((e) => e.type == 'ai.status');
    await api.ai.updateSettings(ApiAiSettingsUpdateQueryUnderstandingEnum.off);
    final event = await next;
    expect(((event.data['roles']! as List).length, event.data['query_understanding']), (5, false));
  });
}
