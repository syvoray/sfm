// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:flutter_riverpod/flutter_riverpod.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:sfm_api/testing.dart';
import 'package:sfm_core/providers.dart';
import 'package:sfm_core/sfm_core.dart';

import 'ai_fixtures.dart';
import 'support.dart';

const everything = ['files', 'ai', 'ingestion', 'search', 'ask'];

SfmPipeline pipeline(String status, Map<String, (String, String?)> stages) => SfmPipeline(
  versionId: 'v1',
  status: SfmPipelineStatus.values.byName(status),
  stages: {
    for (final MapEntry(:key, :value) in stages.entries)
      key: SfmPipelineStage(
        state: value.$1,
        reason: value.$2,
        updatedAt: DateTime.utc(2026, 11, 22),
      ),
  },
);

void main() {
  late CoreHarness h;
  late FakeAccount admin;
  late ProviderContainer c;
  setUp(() async {
    h = await CoreHarness.create();
    admin = h.server.seedAdmin();
    h.server.features = everything;
    c = h.container();
    await signedIn(c);
  });
  tearDown(() => h.dispose());

  test('without the ai and ingestion features there is no AI status and no taxonomy', () async {
    h.server.features = ['files'];
    final plain = h.container();
    await signedIn(plain);
    expect(await plain.read(aiStatusProvider.future), isNull);
    expect(await plain.read(taxonomyProvider.future), isEmpty);
  });

  test('the AI status comes from the server and follows ai.status events', () async {
    h.server.bindAllRolesLocally();
    c.listen(aiStatusProvider, (_, _) {});
    final status = (await c.read(aiStatusProvider.future))!;
    expect(summarizeAiOrigin(status).kind, SfmAiOriginKind.local);
    await until(() => h.server.openEventStreams == 1);
    final unbound = h.server.aiStatusJson()
      ..['roles'] = [
        for (final r in ['chat', 'vision', 'asr', 'embed', 'rerank'])
          {
            'role': r,
            'bound': false,
            'available': false,
            'provider': '',
            'model': '',
            'reason': 'not_configured',
          },
      ];
    h.server.emit('ai.status', unbound);
    await until(() => c.read(aiStatusProvider).value?.role(SfmAiRole.chat).bound == false);
    expect(summarizeAiOrigin(c.read(aiStatusProvider).value!).kind, SfmAiOriginKind.off);
  });

  test('offline, the AI status is the last one saved', () async {
    h.server.bindAllRolesLocally();
    final online = await c.read(aiStatusProvider.future);
    h.server.offline = true;
    expect(await h.container().read(aiStatusProvider.future), online);
  });

  test(
    'pipeline.progress events are kept per node and count only for the version they describe',
    () async {
      final a = h.server.seedFile(
        admin,
        admin.rootId,
        'foto.jpg',
        [1],
        mime: 'image/jpeg',
        pipeline: {
          'version_id': 'v1',
          'status': 'processing',
          'stages': {
            'probe': {'state': 'running', 'updated_at': '2026-11-22T12:00:00Z'},
          },
        },
      );
      c.listen(pipelineStatusProvider, (_, _) {});
      await until(() => h.server.openEventStreams == 1);
      final file = (await c.read(filesRepositoryProvider).file(a.id)).value;
      h.server.emit('pipeline.progress', {
        'node_id': a.id,
        'version_id': file.versionId,
        'status': 'partial',
        'stages': {
          'describe': {
            'state': 'waiting_model',
            'reason': 'model:vision',
            'updated_at': '2026-11-22T12:01:00Z',
          },
        },
      });
      await until(() => c.read(pipelineStatusProvider).containsKey(a.id));
      expect(
        latestPipeline(c.read(pipelineStatusProvider), file)!.status,
        SfmPipelineStatus.partial,
      );
      final older = SfmFile(
        id: a.id,
        spaceId: file.spaceId,
        parentId: file.parentId,
        name: file.name,
        path: file.path,
        size: 1,
        mime: file.mime,
        sha256: 'x',
        versionId: 'another-version',
        versionNo: 2,
        createdAt: file.createdAt,
        updatedAt: file.updatedAt,
        favorite: false,
        tags: const [],
        contentUrl: file.contentUrl,
        pipeline: file.pipeline,
      );
      expect(latestPipeline(c.read(pipelineStatusProvider), older), file.pipeline);
    },
  );

  test('a newer pipeline read from the server wins over an older live one', () async {
    // Analysed while the event stream was down: the final pipeline.progress never came.
    final a = h.server.seedFile(
      admin,
      admin.rootId,
      'foto.jpg',
      [1],
      mime: 'image/jpeg',
      pipeline: {
        'version_id': 'v1',
        'status': 'ready',
        'stages': {
          'probe': {'state': 'done', 'updated_at': '2026-11-22T12:00:00Z'},
          'describe': {'state': 'done', 'updated_at': '2026-11-22T12:05:00Z'},
        },
      },
    );
    c.listen(pipelineStatusProvider, (_, _) {});
    await until(() => h.server.openEventStreams == 1);
    final file = (await c.read(filesRepositoryProvider).file(a.id)).value;
    h.server.emit('pipeline.progress', {
      'node_id': a.id,
      'version_id': file.versionId,
      'status': 'processing',
      'stages': {
        'describe': {'state': 'running', 'updated_at': '2026-11-22T12:03:00Z'},
      },
    });
    await until(() => c.read(pipelineStatusProvider).containsKey(a.id));
    expect(latestPipeline(c.read(pipelineStatusProvider), file)!.status, SfmPipelineStatus.ready);
  });

  test('the pipeline summary names the role it waits for and prefers waiting over failures', () {
    expect(
      summarizePipeline(pipeline('processing', {'probe': ('running', null)})),
      const SfmPipelineSummary(SfmPipelinePhase.analyzing),
    );
    expect(
      summarizePipeline(pipeline('ready', {})),
      const SfmPipelineSummary(SfmPipelinePhase.ready),
    );
    expect(
      summarizePipeline(
        pipeline('partial', {
          'extract_text': ('failed', 'unparseable'),
          'describe': ('waiting_model', 'model:vision'),
        }),
      ),
      const SfmPipelineSummary(
        SfmPipelinePhase.waitingModel,
        role: SfmAiRole.vision,
        stage: 'describe',
        reason: 'model:vision',
      ),
    );
    expect(
      summarizePipeline(pipeline('partial', {'transcribe': ('no_model', 'nomodel:asr')})),
      const SfmPipelineSummary(
        SfmPipelinePhase.noModel,
        role: SfmAiRole.asr,
        stage: 'transcribe',
        reason: 'nomodel:asr',
      ),
    );
    expect(
      summarizePipeline(pipeline('partial', {'analyze': ('waiting_budget', 'budget:chat')})),
      const SfmPipelineSummary(
        SfmPipelinePhase.waitingBudget,
        role: SfmAiRole.chat,
        stage: 'analyze',
        reason: 'budget:chat',
      ),
    );
    expect(
      summarizePipeline(pipeline('partial', {'extract_text': ('failed', 'unparseable')})),
      const SfmPipelineSummary(
        SfmPipelinePhase.failed,
        stage: 'extract_text',
        reason: 'unparseable',
      ),
    );
    expect(summarizePipeline(null), isNull);
  });

  test('corrections, reanalysis, text and transcript go through the analysis repository', () async {
    final a = h.server.seedFile(admin, admin.rootId, 'contrato.pdf', [1], mime: 'application/pdf');
    h.server.setAnalysis(a.id, analysisJson());
    final repo = c.read(analysisRepositoryProvider);
    final fixed = await repo.correct(a.id, const SfmAnalysisCorrection(title: 'Meu contrato'));
    expect((fixed.title, fixed.userFields.contains('title')), ('Meu contrato', true));
    await repo.reanalyze(a.id, everything: true);
    expect(h.server.reanalyzed, ['${a.id}:all']);
    expect(await repo.text(a.id), isNull);
    h.server.setTranscript(a.id, [(761000, 790000, 'o reajuste anual')]);
    expect(
      (await repo.transcript(a.id))!.segments.single.start,
      const Duration(milliseconds: 761000),
    );
  });

  test(
    'a mass reanalysis is estimated first and queued only when sent with dry_run false',
    () async {
      final a = h.server.seedFile(admin, admin.rootId, 'contrato.pdf', [
        1,
      ], mime: 'application/pdf');
      h.server.setAnalysis(a.id, analysisJson());
      final repo = c.read(analysisRepositoryProvider);
      final estimate = await repo.reanalyzeFiles(category: 'legal', dryRun: true);
      expect(
        (estimate.files, estimate.calls, estimate.inputTokens, estimate.external, estimate.queued),
        (1, 1, 2000, false, null),
      );
      expect(h.server.reanalyzed, isEmpty);
      expect((await repo.reanalyzeFiles(category: 'legal', dryRun: false)).queued, 1);
      expect(h.server.reanalyzed, ['${a.id}:analysis']);
    },
  );

  test('accepting the suggested name renames the file and dismisses the suggestion', () async {
    final a = h.server.seedFile(admin, admin.rootId, 'IMG_2034.jpg', [1], mime: 'image/jpeg');
    h.server.setAnalysis(a.id, analysisJson()..['suggested_name'] = 'praia-santos-2024.jpg');
    final file = (await c.read(filesRepositoryProvider).file(a.id)).value;
    final renamed = await c.read(analysisRepositoryProvider).acceptSuggestedName(file);
    expect((renamed.name, renamed.analysis!.suggestedName), ('praia-santos-2024.jpg', ''));
    expect(renamed.analysis!.userFields, contains('suggested_name'));
    expect(h.server.nodeAt(admin, '/praia-santos-2024.jpg'), isNotNull);
  });

  test('the taxonomy is kept for offline use', () async {
    expect(await c.read(taxonomyProvider.future), hasLength(13));
    h.server.offline = true;
    final offline = h.container();
    await offline.read(serverConnectionProvider.future); // the repositories need the server
    expect((await offline.read(analysisRepositoryProvider).taxonomy()).first.key, 'finance');
  });

  test('the admin repository speaks Sfm types', () async {
    final repo = c.read(aiAdminRepositoryProvider);
    final connection = await repo.createConnection(
      const SfmAiConnectionInput(
        name: 'vLLM',
        presetId: 'vllm',
        baseUrl: 'http://192.168.1.20:8000/v1',
      ),
    );
    expect((connection.locality, connection.needsConfirmation), (SfmAiLocality.local, false));
    expect(
      (await repo.discover(connection.id)).map((m) => m.name),
      contains('Qwen/Qwen3-Embedding-8B'),
    );
    final model = await repo.registerModel(
      connectionId: connection.id,
      name: 'Qwen/Qwen3-Embedding-8B',
      roles: {SfmAiRole.embed},
    );
    expect(model.roles, {SfmAiRole.embed}); // only the roles asked for
    expect((await repo.preview(SfmAiRole.embed, model.id)).sends, [
      SfmAiDataKind.passages,
      SfmAiDataKind.queries,
    ]);
    expect((await repo.bind(SfmAiRole.embed, model.id)).status.available, isTrue);
    expect((await repo.roles()).map((b) => b.role), SfmAiRole.values);
    expect((await repo.setQueryUnderstanding(SfmQueryUnderstanding.off)).effective, isFalse);
    await repo.usage(from: DateTime.utc(2026, 11, 1), to: DateTime.utc(2026, 11, 22));
    expect(
      h.server.requests.lastWhere((r) => r.uri.path == '/v1/admin/ai/usage').uri.query,
      'from=2026-11-01&to=2026-11-22',
    );
    expect((await repo.reindex(quantization: 'binary')).state, SfmIndexState.reindexing);
    expect((await repo.queueStats()).kinds, isEmpty);
  });
}
