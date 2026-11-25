// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

import 'package:dio/dio.dart';
import 'package:sfm_api/models.dart';
import 'package:test/test.dart';

const _id = '018f3b5e-7c1a-7000-8000-000000000010';

Map<String, Object?> contractFile() => {
  'id': _id,
  'space_id': '018f3b5e-7c1a-7000-8000-000000000001',
  'parent_id': '018f3b5e-7c1a-7000-8000-000000000002',
  'name': 'contract.pdf',
  'path': '/Docs/contract.pdf',
  'size': 12,
  'mime': 'application/pdf',
  'sha256': 'ab12',
  'version_id': '018f3b5e-7c1a-7000-8000-000000000003',
  'version_no': 2,
  'client_mtime': null,
  'media_kind': null,
  'category': null,
  'created_by': '018f3b5e-7c1a-7000-8000-000000000004',
  'created_at': '2026-11-22T10:00:00Z',
  'updated_at': '2026-11-22T10:05:00Z',
  'favorite': false,
  'tags': [
    {'name': 'aluguel', 'source': 'user'},
    {'name': 'reajuste', 'source': 'ai'},
  ],
  'content_url': '/v1/files/$_id/content?t=abc',
  'pipeline': {
    'version_id': '018f3b5e-7c1a-7000-8000-000000000003',
    'status': 'partial',
    'stages': {
      'probe': {'state': 'done', 'updated_at': '2026-11-22T10:01:00Z'},
      'describe': {
        'state': 'waiting_model',
        'reason': 'model:vision',
        'updated_at': '2026-11-22T10:02:00Z',
      },
    },
  },
};

void main() {
  test('ApiFile reads a contract-shaped file, nullable fields and the pipeline', () {
    final file = ApiFile.fromJson(contractFile());
    expect(file.name, 'contract.pdf');
    expect(file.clientMtime, isNull);
    expect(file.mediaKind, isNull);
    expect(file.createdAt, DateTime.utc(2026, 11, 22, 10));
    expect(file.tags.map((t) => t.source), [ApiTagSource.user, ApiTagSource.ai]);
    expect(file.pipeline!.status.toString(), 'partial');
    expect(file.pipeline!.stages['describe']!.state.toString(), 'waiting_model');
    expect(file.pipeline!.stages['describe']!.reason, 'model:vision');
  });

  test('a value a newer server added to an enum does not break parsing', () {
    final node = ApiNode.fromJson({
      'id': _id,
      'space_id': _id,
      'parent_id': null,
      'kind': 'symlink',
      'name': '',
      'size': 0,
      'mime': '',
      'current_version_id': null,
      'created_by': _id,
      'created_at': '2026-11-22T10:00:00Z',
      'updated_at': '2026-11-22T10:00:00Z',
      'trashed_at': null,
    });
    expect(node.kind, ApiNodeKind.unknownDefaultOpenApi);
    expect(node.parentId, isNull);
  });

  test('a last page keeps next_cursor as an explicit null', () {
    final page = ApiNodePage.fromJson({'items': <Object?>[], 'next_cursor': null});
    expect(page.nextCursor, isNull);
    expect(page.toJson().containsKey('next_cursor'), isTrue);
  });

  test('server-info limits are integers keyed by name', () {
    final info = ApiServerInfo.fromJson({
      'name': 'Syvoray File Master',
      'version': '0.1.0',
      'commit': 'abc',
      'api_version': 'v1',
      'instance_id': _id,
      'min_client_version': '0.1.0',
      'features': ['files'],
      'limits': {'max_upload_bytes': 53687091200},
    });
    expect(info.limits['max_upload_bytes'], 53687091200);
    expect(info.features, ['files']);
  });

  test('there is one operations class per contract tag', () {
    final dio = Dio();
    expect([
      AuthApi(dio),
      AdminApi(dio),
      NodesApi(dio),
      FilesApi(dio),
      TagsApi(dio),
      SystemApi(dio),
    ], hasLength(6));
  });
}
