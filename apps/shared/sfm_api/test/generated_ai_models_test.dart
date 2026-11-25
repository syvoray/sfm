// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:dio/dio.dart';
import 'package:sfm_api/models.dart';
import 'package:test/test.dart';

const _id = '018f3b5e-7c1a-7000-8000-000000000010';
const _version = '018f3b5e-7c1a-7000-8000-000000000003';

Map<String, Object?> fileJson() => {
  'id': _id,
  'space_id': '018f3b5e-7c1a-7000-8000-000000000001',
  'parent_id': '018f3b5e-7c1a-7000-8000-000000000002',
  'name': 'contrato.pdf',
  'path': '/contrato.pdf',
  'size': 12,
  'mime': 'application/pdf',
  'sha256': 'ab12',
  'version_id': _version,
  'version_no': 1,
  'client_mtime': null,
  'media_kind': 'document',
  'category': 'legal',
  'created_by': '018f3b5e-7c1a-7000-8000-000000000004',
  'created_at': '2026-11-22T10:00:00Z',
  'updated_at': '2026-11-22T10:05:00Z',
  'favorite': false,
  'tags': <Object?>[],
  'content_url': '/v1/files/$_id/content?t=abc',
};

Map<String, Object?> analysisJson() => {
  'version_id': _version,
  'title': 'Contrato de locação',
  'summary': 'Aluguel do apartamento da praia.',
  'category': 'legal',
  'doc_type': 'contrato',
  'language': 'pt-BR',
  'entities': {
    'people': ['Ana Souza'],
    'organizations': <Object?>[],
    'places': ['Santos'],
    'products': <Object?>[],
  },
  'key_dates': [
    {'date': '2024-03-15', 'label': 'assinatura'},
  ],
  'amounts': [
    {'value': 2500.0, 'currency': 'BRL', 'label': 'aluguel mensal'},
  ],
  'sensitivity': 'personal',
  'suggested_name': 'contrato-locacao-praia.pdf',
  'confidence': 0.92,
  'model': 'fake-chat',
  'user_fields': ['title'],
  'updated_at': '2026-11-22T10:06:00Z',
};

void main() {
  test('a file carries its analysis', () {
    final file = ApiFile.fromJson(fileJson()..['analysis'] = analysisJson());
    final a = file.analysis!;
    expect(
      (a.title, a.category, a.sensitivity.toString(), a.suggestedName),
      ('Contrato de locação', 'legal', 'personal', 'contrato-locacao-praia.pdf'),
    );
    expect(a.userFields.map((f) => f.toString()), ['title']);
    expect((a.keyDates.single.label, a.amounts.single.value), ('assinatura', 2500.0));
    expect(a.entities.places, ['Santos']);
    expect(ApiFile.fromJson(fileJson()).analysis, isNull);
  });

  test('a folder listing entry carries the file', () {
    Map<String, Object?> node() => {
      'id': _id,
      'space_id': '018f3b5e-7c1a-7000-8000-000000000001',
      'parent_id': '018f3b5e-7c1a-7000-8000-000000000002',
      'kind': 'file',
      'name': 'contrato.pdf',
      'size': 12,
      'mime': 'application/pdf',
      'current_version_id': _version,
      'created_by': '018f3b5e-7c1a-7000-8000-000000000004',
      'created_at': '2026-11-22T10:00:00Z',
      'updated_at': '2026-11-22T10:05:00Z',
      'trashed_at': null,
    };
    expect(
      ApiNode.fromJson(node()..['file'] = (fileJson()..['analysis'] = analysisJson()))
          .file!
          .analysis!
          .category,
      'legal',
    );
    expect(ApiNode.fromJson(node()).file, isNull);
  });

  test('AI status reads roles, locality and reasons; an unknown reason does not break parsing', () {
    final status = ApiAiStatus.fromJson({
      'roles': [
        {
          'role': 'chat',
          'bound': true,
          'available': true,
          'locality': 'local',
          'provider': 'Local AI',
          'model': 'fake-chat',
        },
        {
          'role': 'asr',
          'bound': false,
          'available': false,
          'provider': '',
          'model': '',
          'reason': 'not_configured',
        },
        {
          'role': 'vision',
          'bound': true,
          'available': false,
          'locality': 'external',
          'provider': 'Cloud',
          'model': 'x',
          'reason': 'quota_gone',
        },
      ],
      'query_understanding': true,
    });
    expect(status.roles.map((r) => r.role), [ApiAiRole.chat, ApiAiRole.asr, ApiAiRole.vision]);
    expect(
      (status.roles[0].locality.toString(), status.roles[1].reason.toString()),
      ('local', 'not_configured'),
    );
    expect(status.roles[2].reason, ApiAiRoleStatusReasonEnum.unknownDefaultOpenApi);
    expect(status.queryUnderstanding, isTrue);
  });

  test('notes, search responses and the ask done event parse', () {
    final note = ApiNote.fromJson({
      'id': 'n1',
      'node_id': _id,
      'author_id': 'u1',
      'kind': 'voice',
      'text': '',
      'transcript_status': 'pending',
      'duration_ms': 42000,
      'audio_url': '/v1/notes/n1/audio?t=xyz',
      'created_at': '2026-11-22T10:00:00Z',
      'updated_at': '2026-11-22T10:00:00Z',
    });
    expect(
      (note.kind.toString(), note.transcriptStatus.toString(), note.durationMs, note.audioUrl),
      ('voice', 'pending', 42000, '/v1/notes/n1/audio?t=xyz'),
    );
    final search = ApiSearchResponse.fromJson({
      'hits': [
        {
          'file': fileJson(),
          'score': 0.91,
          'matches': [
            {
              'chunk_id': 'c1',
              'kind': 'transcript',
              'text': 'o reajuste anual',
              'locator': {'start_ms': 761000, 'end_ms': 790000},
              'score': 0.91,
            },
          ],
        },
      ],
      'applied_filters': {
        'media_kinds': ['video'],
      },
      'inferred_filters': {
        'media_kinds': ['video'],
      },
      'degraded': [
        {'code': 'dense_incomplete', 'coverage': 0.62},
      ],
      'timings_ms': {'total': 12},
      'next_cursor': null,
    });
    expect(search.hits.single.matches.single.locator.startMs, 761000);
    expect(
      (search.degraded.single.code.toString(), search.degraded.single.coverage),
      ('dense_incomplete', 0.62),
    );
    expect(search.inferredFilters.mediaKinds!.map((k) => k.toString()), ['video']);
    final done = ApiAskDoneEvent.fromJson({
      'outcome': 'answered',
      'usage': {'input_tokens': 120, 'output_tokens': 9},
      'degraded': <Object?>[],
      'citations': [1, 3],
    });
    expect((done.outcome.toString(), done.usage.outputTokens), ('answered', 9));
    expect(done.citations, [1, 3]);
  });

  test('the AI routes have their operation classes', () {
    final dio = Dio();
    expect([
      AiApi(dio),
      InsightsApi(dio),
      NotesApi(dio),
      TaxonomyApi(dio),
      SearchApi(dio),
      IndexApi(dio),
    ], hasLength(6));
  });
}
