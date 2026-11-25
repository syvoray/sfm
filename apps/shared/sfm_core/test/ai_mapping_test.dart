// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_api/models.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';

import 'ai_fixtures.dart';
import 'support.dart';

SfmAiStatus status(List<Map<String, Object?>> roles) =>
    aiStatusFromApi(ApiAiStatus.fromJson({'roles': roles, 'query_understanding': false}));
final unbound = [
  for (final r in ['chat', 'vision', 'asr', 'embed', 'rerank'])
    roleJson(
      r,
      bound: false,
      available: false,
      locality: null,
      provider: '',
      model: '',
      reason: 'not_configured',
    ),
];

void main() {
  test('a file maps its analysis and its notes count, also as a folder listing entry', () {
    final file = fileFromApi(
      ApiFile.fromJson(fileJson(analysis: analysisJson())..['notes_count'] = 2),
      base,
    );
    final a = file.analysis!;
    expect(
      (a.title, a.category, a.sensitivity, a.suggestedName, a.confidence),
      ('Contrato de locação', 'legal', SfmSensitivity.personal, 'contrato-locacao.pdf', 0.92),
    );
    expect(a.userFields, {'title'});
    expect(a.keyDates, [SfmKeyDate(date: DateTime.utc(2024, 3, 15), label: 'assinatura')]);
    expect(a.entities, const SfmEntities(people: ['Ana Souza'], places: ['Santos']));
    expect((file.notesCount, fileFromApi(ApiFile.fromJson(fileJson()), base).notesCount), (2, 0));
    final node = ApiNode.fromJson(nodeJson(file: fileJson(analysis: analysisJson())));
    expect(nodeFromApi(node, baseUrl: base).file!.analysis!.category, 'legal');
  });

  test('server-info gives the voice note limit when the server announces it', () {
    SfmServerInfo info(Map<String, int> limits) => serverInfoFromApi(
      ApiServerInfo.fromJson({
        'name': 'Syvoray File Master',
        'version': '0.1.0',
        'commit': 'abc',
        'api_version': 'v1',
        'instance_id': fileId,
        'min_client_version': '0.1.0',
        'features': ['files', 'ingestion'],
        'limits': limits,
      }),
    );
    expect(
      info({'max_upload_bytes': 1, 'note_max_duration_ms': 120000}).noteMaxDuration,
      const Duration(minutes: 2),
    );
    expect(info({'max_upload_bytes': 1}).noteMaxDuration, isNull);
  });

  test('a mass reanalysis estimate keeps its numbers', () {
    final estimate = reanalyzeEstimateFromApi(
      ApiReanalyzeEstimate.fromJson({
        'files': 3,
        'calls': 3,
        'input_tokens': 6000,
        'external': true,
        'queued': 3,
      }),
    );
    expect(
      (estimate.files, estimate.calls, estimate.inputTokens, estimate.external, estimate.queued),
      (3, 3, 6000, true, 3),
    );
  });

  test('what this app cannot fully read errs toward external', () {
    // A bound role whose locality is missing or newer than this app does not pass for local.
    final unknown = status([
      roleJson('chat', locality: null),
      roleJson('embed', locality: 'orbital'),
    ]);
    expect(summarizeAiOrigin(unknown).kind, SfmAiOriginKind.external);
    final connection = connectionFromApi(
      ApiAiConnection.fromJson({
        'id': 'c1',
        'name': 'Somewhere',
        'preset': 'openai-compatible',
        'base_url': 'http://203.0.113.9/v1',
        'has_credential': false,
        'extra_header_names': <Object?>[],
        'locality': 'orbital',
        'external_confirmed': false,
        'options': <String, Object?>{},
        'max_concurrency': 4,
        'requests_per_minute': 0,
        'budgets': <String, Object?>{},
        'enabled': true,
        'health': 'up',
        'created_at': '2026-11-22T10:00:00Z',
        'updated_at': '2026-11-22T10:00:00Z',
      }),
    );
    expect((connection.locality, connection.needsConfirmation), (SfmAiLocality.external, true));
    // The external confirmation names every kind of data that leaves, a newer one as other data.
    final preview = previewFromApi(
      ApiAiRolePreview.fromJson({
        'role': 'chat',
        'model_id': 'm1',
        'external': true,
        'provider': 'OpenRouter',
        'sends': ['file_text', 'screenshots', 'telemetry'],
        'needs_external_confirmation': true,
        'needs_estimate_confirmation': false,
        'estimate': {'calls': 0, 'units': 0.0, 'unit': 'tokens'},
      }),
    );
    expect(preview.sends, [SfmAiDataKind.fileText, SfmAiDataKind.other]);
  });

  test('AI status keeps the five roles in order and summarizes where the AI runs', () {
    final local = status([
      for (final r in ['chat', 'vision', 'asr', 'embed', 'rerank']) roleJson(r),
    ]);
    expect(local.roles.map((r) => r.role), SfmAiRole.values);
    expect(
      summarizeAiOrigin(local),
      const SfmAiOriginSummary(
        kind: SfmAiOriginKind.local,
        providers: ['Local AI'],
        attention: false,
      ),
    );
    final mixed = status([
      roleJson('chat', locality: 'external', provider: 'OpenRouter'),
      roleJson('embed'),
      roleJson('quantum'),
    ]);
    expect(mixed.roles.map((r) => r.role), [SfmAiRole.chat, SfmAiRole.embed]);
    expect(
      summarizeAiOrigin(mixed),
      const SfmAiOriginSummary(
        kind: SfmAiOriginKind.mixed,
        providers: ['OpenRouter', 'Local AI'],
        attention: false,
      ),
    );
    expect(
      mixed.role(SfmAiRole.asr),
      const SfmAiRoleStatus(
        role: SfmAiRole.asr,
        bound: false,
        available: false,
        provider: '',
        model: '',
        reason: 'not_configured',
      ),
    );
    final down = status([roleJson('chat', available: false, reason: 'connection_down')]);
    expect(summarizeAiOrigin(down).attention, isTrue);
    expect(summarizeAiOrigin(status(unbound)).kind, SfmAiOriginKind.off);
  });

  test('roles in another order come back in the order of SfmAiRole', () {
    final shuffled = status([roleJson('rerank'), roleJson('asr'), roleJson('chat')]);
    expect(shuffled.roles.map((r) => r.role), [SfmAiRole.chat, SfmAiRole.asr, SfmAiRole.rerank]);
  });

  test('ai.status and pipeline.progress events map like the responses', () {
    final data = {
      'roles': [roleJson('chat')],
      'query_understanding': true,
    };
    expect(aiStatusFromEvent(data), aiStatusFromApi(ApiAiStatus.fromJson(data)));
    final pipeline = pipelineFromEvent({
      'node_id': fileId,
      'version_id': 'v1',
      'status': 'partial',
      'stages': {
        'describe': {
          'state': 'waiting_model',
          'reason': 'model:vision',
          'updated_at': '2026-11-22T10:02:00Z',
        },
      },
    });
    expect(
      pipeline,
      SfmPipeline(
        versionId: 'v1',
        status: SfmPipelineStatus.partial,
        stages: {
          'describe': SfmPipelineStage(
            state: 'waiting_model',
            reason: 'model:vision',
            updatedAt: DateTime.utc(2026, 11, 22, 10, 2),
          ),
        },
      ),
    );
  });

  test('notes resolve the recording URL; a text note has none', () {
    Map<String, Object?> note(String kind) => {
      'id': 'n1',
      'node_id': fileId,
      'author_id': 'u1',
      'kind': kind,
      'text': kind == 'voice' ? '' : 'olá',
      if (kind == 'voice') ...{
        'transcript_status': 'pending',
        'duration_ms': 42000,
        'audio_url': '/v1/notes/n1/audio?t=x',
      },
      'created_at': '2026-11-22T10:00:00Z',
      'updated_at': '2026-11-22T10:00:00Z',
    };
    final voice = noteFromApi(ApiNote.fromJson(note('voice')), base);
    expect(
      (voice.isVoice, voice.transcriptStatus, voice.duration),
      (true, SfmTranscriptStatus.pending, const Duration(seconds: 42)),
    );
    expect(voice.audioUrl.toString(), 'http://nas.local:8080/v1/notes/n1/audio?t=x');
    final text = noteFromApi(ApiNote.fromJson(note('text')), base);
    expect((text.isVoice, text.transcriptStatus, text.audioUrl), (false, null, null));
  });

  test('search results map matches, locators, filters and degraded notices', () {
    final result = searchResultFromApi(
      ApiSearchResponse.fromJson({
        'hits': [
          {
            'file': fileJson(),
            'score': 0.91,
            'matches': [
              {
                'chunk_id': 'c1',
                'kind': 'transcript',
                'text': 'o reajuste',
                'locator': {'start_ms': 761000, 'end_ms': 790000},
                'score': 0.91,
              },
              {
                'chunk_id': 'c2',
                'kind': 'note',
                'text': 'renegociar',
                'locator': {'note_id': 'n1'},
                'score': 0.5,
              },
            ],
          },
        ],
        'applied_filters': {
          'media_kinds': ['video', 'hologram'],
        },
        'inferred_filters': {
          'media_kinds': ['video'],
        },
        'degraded': [
          {'code': 'dense_incomplete', 'coverage': 0.62},
          {'code': 'warp_drive_offline'},
        ],
        'timings_ms': {'total': 12},
        'next_cursor': 'o:20',
      }),
      base,
    );
    final matches = result.hits.single.matches;
    expect(
      (matches[0].kind, matches[0].locator.start, matches[0].locator.end),
      (
        SfmMatchKind.transcript,
        const Duration(milliseconds: 761000),
        const Duration(milliseconds: 790000),
      ),
    );
    expect((matches[1].kind, matches[1].locator.noteId), (SfmMatchKind.note, 'n1'));
    expect(result.applied.mediaKinds, [SfmMediaKind.video]);
    expect(result.degraded, const [
      SfmDegraded(SfmDegradedCode.denseIncomplete, coverage: 0.62),
      SfmDegraded(SfmDegradedCode.unknown),
    ]);
    expect(result.nextCursor, 'o:20');
  });

  test('filters list their removable values, drop one, and round-trip', () {
    final filters = SfmSearchFilters(
      mediaKinds: const [SfmMediaKind.image, SfmMediaKind.video],
      tags: const ['aluguel'],
      date: SfmDateRange(field: SfmDateField.capturedAt, from: DateTime.utc(2023)),
    );
    expect(filters.values, const [
      SfmFilterValue(SfmFilterField.mediaKind, 'image'),
      SfmFilterValue(SfmFilterField.mediaKind, 'video'),
      SfmFilterValue(SfmFilterField.tag, 'aluguel'),
      SfmFilterValue(SfmFilterField.date),
    ]);
    expect(filters.without(const SfmFilterValue(SfmFilterField.mediaKind, 'video')).mediaKinds, [
      SfmMediaKind.image,
    ]);
    expect(filters.without(const SfmFilterValue(SfmFilterField.date)).date, isNull);
    expect(filtersToApi(filters).toJson(), {
      'media_kinds': ['image', 'video'],
      'tags': ['aluguel'],
      'date': {'field': 'captured_at', 'from': '2023-01-01T00:00:00.000Z'},
    });
    expect(filtersFromApi(filtersToApi(filters)), filters);
    expect(const SfmSearchFilters().isEmpty, isTrue);
  });

  test('ask sources and the done event map', () {
    final source = askSourceFromApi(
      ApiAskSource.fromJson({
        'number': 1,
        'node_id': fileId,
        'chunk_id': 'c1',
        'file_name': 'contrato.pdf',
        'kind': 'content',
        'text': 'Cláusula 5ª',
        'locator': {'page': 3},
      }),
    );
    expect(
      (source.number, source.kind, source.locator.page, source.title),
      (1, SfmMatchKind.content, 3, null),
    );
    final done = askDoneFromApi(
      ApiAskDoneEvent.fromJson({
        'outcome': 'no_sources',
        'usage': {'input_tokens': 0, 'output_tokens': 0},
        'degraded': [
          {'code': 'rerank_unavailable'},
        ],
        'citations': <Object?>[],
      }),
    );
    expect(
      (done.outcome, done.degraded.single.code),
      (SfmAskOutcome.noSources, SfmDegradedCode.rerankUnavailable),
    );
    expect(done.citations, isEmpty);
  });

  test('administration types: presets, connections, models with sources and probes, '
      'previews and usage', () {
    final preset = presetFromApi(
      ApiAiPreset.fromJson({...fakeAiPresets.firstWhere((p) => p['id'] == 'openrouter')}),
    );
    expect(
      (preset.cloud, preset.needsKey, preset.discoversModels, preset.roles[SfmAiRole.rerank]),
      (true, true, true, 'rerank-http'),
    );
    final connection = connectionFromApi(
      ApiAiConnection.fromJson({
        'id': 'c1',
        'name': 'OpenRouter',
        'preset': 'openrouter',
        'base_url': 'https://openrouter.ai/api/v1',
        'has_credential': true,
        'extra_header_names': <Object?>[],
        'locality': 'external',
        'external_confirmed': false,
        'options': <String, Object?>{},
        'max_concurrency': 4,
        'requests_per_minute': 0,
        'budgets': {
          'chat': {'mode': 'units', 'limit': 1000000.0},
        },
        'enabled': true,
        'health': 'up',
        'created_at': '2026-11-22T10:00:00Z',
        'updated_at': '2026-11-22T10:00:00Z',
      }),
    );
    expect((connection.needsConfirmation, connection.health), (true, SfmAiHealth.up));
    expect(connection.budgets, {
      SfmAiRole.chat: const SfmAiBudget(SfmBudgetMode.units, limit: 1000000),
    });
    final model = modelFromApi(
      ApiAiModel.fromJson({
        'id': 'm1',
        'connection_id': 'c1',
        'name': 'Qwen/Qwen3.8-27B',
        'roles': ['chat', 'vision'],
        'adapters': {'chat': 'openai'},
        'family': 'qwen3.8-27b',
        'profile': {
          'embed': {'dimension': 4096},
          'chat': {'context_tokens': 262144},
        },
        'profile_sources': {'chat.context_tokens': 'catalog', 'embed.dimension': 'probe'},
        'manual_profile': <String, Object?>{},
        'missing': false,
        'failing': false,
        'probes': [
          {
            'id': 'p1',
            'model_id': 'm1',
            'role': 'chat',
            'outcome': 'passed',
            'latency_ms': 1800,
            'error': '',
            'checks': <Object?>[],
            'created_at': '2026-11-22T10:00:00Z',
          },
        ],
        'created_at': '2026-11-22T10:00:00Z',
        'updated_at': '2026-11-22T10:00:00Z',
      }),
    );
    expect(model.profile, const [
      SfmAiProfileValue(path: 'chat.context_tokens', value: 262144, source: 'catalog'),
      SfmAiProfileValue(path: 'embed.dimension', value: 4096, source: 'probe'),
    ]);
    expect(
      (model.probes[SfmAiRole.chat]!.outcome, model.probes[SfmAiRole.chat]!.latency),
      (SfmProbeOutcome.passed, const Duration(milliseconds: 1800)),
    );
    final preview = previewFromApi(
      ApiAiRolePreview.fromJson({
        'role': 'rerank',
        'model_id': 'm1',
        'external': true,
        'provider': 'OpenRouter',
        'sends': ['queries', 'candidate_passages'],
        'needs_external_confirmation': true,
        'needs_estimate_confirmation': false,
        'estimate': {'calls': 0, 'units': 0.0, 'unit': 'documents'},
      }),
    );
    expect(preview.sends, [SfmAiDataKind.queries, SfmAiDataKind.candidatePassages]);
    expect(preview.sends, aiDataSentBy(SfmAiRole.rerank));
    expect(
      (preview.estimate.unit, preview.estimate.cost, preview.estimate.exceedsBudget),
      (SfmAiUnit.documents, null, false),
    );
    final usage = usageFromApi(
      ApiAiUsageReport.fromJson({
        'items': [
          {
            'day': '2026-11-21',
            'connection_id': 'c1',
            'model_id': 'm1',
            'role': 'asr',
            'background': true,
            'requests': 2,
            'input_tokens': 0,
            'output_tokens': 0,
            'audio_seconds': 75.5,
            'documents': 0,
            'estimated_cost': 0.01,
          },
        ],
        'budgets': [
          {
            'connection_id': 'c1',
            'role': 'asr',
            'mode': 'cost',
            'limit': 1.0,
            'used': 0.01,
            'exhausted': false,
          },
        ],
      }),
    );
    expect(
      (usage.rows.single.day, usage.rows.single.role, usage.rows.single.audioSeconds),
      (DateTime.utc(2026, 11, 21), SfmAiRole.asr, 75.5),
    );
    expect((usage.budgets.single.mode, usage.budgets.single.limit), (SfmBudgetMode.cost, 1.0));
  });

  test('inputs become the request bodies', () {
    expect(
      connectionCreateToApi(
        const SfmAiConnectionInput(
          name: 'OpenRouter',
          presetId: 'openrouter',
          apiKey: 'sk-x',
          budgets: {SfmAiRole.chat: SfmAiBudget(SfmBudgetMode.cost, limit: 5)},
        ),
      ).toJson(),
      {
        'name': 'OpenRouter',
        'preset': 'openrouter',
        'api_key': 'sk-x',
        'budgets': {
          'chat': {'mode': 'cost', 'limit': 5.0},
        },
      },
    );
    expect(
      connectionUpdateToApi(const SfmAiConnectionInput(apiKey: '', confirmExternal: true)).toJson(),
      {'api_key': '', 'confirm_external': true},
    );
    expect(() => connectionCreateToApi(const SfmAiConnectionInput(name: 'x')), throwsArgumentError);
    expect(
      analysisCorrectionToApi(const SfmAnalysisCorrection(dismissSuggestedName: true)).toJson(),
      {'suggested_name': ''},
    );
    expect(
      analysisCorrectionToApi(const SfmAnalysisCorrection(title: 'Meu contrato', category: 'home'))
          .toJson(),
      {'title': 'Meu contrato', 'category': 'home'},
    );
    expect(taxonomyToApi(const [SfmTaxonomyCategory(key: 'home', label: 'Home')]).toJson(), {
      'categories': [
        {'key': 'home', 'label': 'Home'},
      ],
    });
    expect(queryUnderstandingToApi(SfmQueryUnderstanding.on).toString(), 'on');
  });

  test(
    'every bound role external, citations once in order, profile leaves, bodies without defaults',
    () {
      final cloud = status([
        roleJson('chat', locality: 'external', provider: 'OpenRouter'),
        roleJson('asr', locality: 'external', provider: 'OpenRouter'),
      ]);
      expect(
        summarizeAiOrigin(cloud),
        const SfmAiOriginSummary(
          kind: SfmAiOriginKind.external,
          providers: ['OpenRouter'],
          attention: false,
        ),
      );
      final done = askDoneFromApi(
        ApiAskDoneEvent.fromJson({
          'outcome': 'answered',
          'usage': {'input_tokens': 1, 'output_tokens': 1},
          'degraded': <Object?>[],
          'citations': [3, 1, 3],
        }),
      );
      expect(done.citations, [1, 3]);
      final model = modelFromApi(
        ApiAiModel.fromJson({
          'id': 'm1',
          'connection_id': 'c1',
          'name': 'x',
          'roles': ['chat'],
          'adapters': <String, Object?>{},
          'family': 'x',
          'profile': {
            'rerank': {'max_docs': 100},
            'asr': {'max_clip_seconds': 30},
            'chat': {
              'reasoning': {
                'effort': {'type': 'enum'},
              },
            },
          },
          'profile_sources': {'rerank.max_docs': 'manual'},
          'manual_profile': <String, Object?>{},
          'missing': false,
          'failing': false,
          'probes': <Object?>[],
          'created_at': '2026-11-22T10:00:00Z',
          'updated_at': '2026-11-22T10:00:00Z',
        }),
      );
      expect(model.profile.map((v) => (v.path, v.source)), [
        ('asr.max_clip_seconds', null),
        ('chat.reasoning', null),
        ('rerank.max_docs', 'manual'),
      ]);
      expect(model.profile[1].value, {
        'effort': {'type': 'enum'},
      });
      expect(connectionUpdateToApi(const SfmAiConnectionInput(name: 'x')).toJson(), {'name': 'x'});
      expect(filtersToApi(const SfmSearchFilters(tags: ['a'])).toJson(), {
        'tags': ['a'],
      });
    },
  );

  test('index status and queue stats map', () {
    final index = indexStatusFromApi(
      ApiIndexStatus.fromJson({...fakeIndexReady, 'reindex_required': 'canary_mismatch'}),
    );
    expect(
      (index.state, index.coverage, index.reindexRequired, index.targets.single.state),
      (SfmIndexState.ready, 1.0, 'canary_mismatch', 'active'),
    );
    final queue = queueStatsFromApi(
      ApiQueueStats.fromJson({
        'kinds': [
          {
            'kind': 'transcribe',
            'queued': 1,
            'running': 0,
            'parked': 4,
            'failed': 0,
            'done': 2,
            'oldest_queued_seconds': 90.0,
          },
        ],
        'parked': [
          {'reason': 'nomodel:asr', 'jobs': 4},
        ],
        'oldest_queued_seconds': 90.0,
      }),
    );
    expect(
      (queue.kinds.single.oldestQueued, queue.oldestQueued),
      (const Duration(seconds: 90), const Duration(seconds: 90)),
    );
    expect(queue.parked, {'nomodel:asr': 4});
  });

  test('the folder listing keeps each file, also from the cache', () async {
    final h = await CoreHarness.create();
    addTearDown(h.dispose);
    final admin = h.server.seedAdmin();
    final c = h.container();
    await signedIn(c);
    final a = h.server.seedFile(admin, admin.rootId, 'contrato.pdf', [1], mime: 'application/pdf');
    h.server.setAnalysis(a.id, analysisJson());
    final online = await c.read(nodesRepositoryProvider).children(admin.rootId);
    expect(online.value.items.single.file!.analysis!.category, 'legal');
    h.server.offline = true;
    final offline = await c.read(nodesRepositoryProvider).children(admin.rootId);
    expect(
      (offline.offline, offline.value.items.single.file!.analysis!.title),
      (true, 'Contrato de locação'),
    );
  });
}
