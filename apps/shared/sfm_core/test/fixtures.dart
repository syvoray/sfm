// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

const _id = '018f3b5e-7c1a-7000-8000-000000000010';

/// The file of contract §4 as GET /v1/files/{id} returns it (the map of sfm_api's
/// generated_models_test).
Map<String, Object?> contractFileJson() => {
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
